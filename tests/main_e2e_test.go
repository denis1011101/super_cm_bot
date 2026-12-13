package tests

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denis1011101/super_cm_bot/app"
	"github.com/denis1011101/super_cm_bot/app/handlers"
	"github.com/denis1011101/super_cm_bot/tests/testutils"
	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	_ "github.com/mattn/go-sqlite3"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type synchronizedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func TestMain(m *testing.M) {
	// Установка фиктивного токена
	if err := os.Setenv("BOT_TOKEN", "fake-token"); err != nil {
		log.Fatalf("Failed to set BOT_TOKEN: %v", err)
	}
	log.Println("Используется фиктивный токен.")

	// Запуск тестов
	code := m.Run()
	os.Exit(code)
}

func TestBotE2E(t *testing.T) {
	klewoRe := regexp.MustCompile(`@\S+\s+кл[её]во[!?]?`)

	// Настройка тестовой среды
	_, restoreFunc := testutils.SetupTestEnvironment(t, false)
	defer restoreFunc()

	// Инициализация базы данных
	db, err := app.InitDB()
	if err != nil {
		t.Fatalf("Failed to initialize database: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Fatalf("Error closing database: %v", err)
		}
	}()

	// Проверка, что таблица создана
	var tableName string
	err = db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='pens';").Scan(&tableName)
	if err != nil {
		t.Fatalf("Table 'pens' does not exist: %v", err)
	}
	if tableName != "pens" {
		t.Fatalf("Expected table name 'pens', but got %s", tableName)
	}

	// Вставляем тестовые данные с давней датой, чтобы существующие пользователи
	// могли сразу выполнить команды.
	insertDataQuery := `
    INSERT INTO pens (pen_name, tg_pen_id, tg_chat_id, pen_length, pen_last_update_at, handsome_count, handsome_last_update_at, unhandsome_count, unhandsome_last_update_at)
    VALUES ('testuser1', 11111111, -987654321, 5, '2024-09-13 08:53:49+00:00', 10, '2024-09-18 21:04:00+00:00', 8, '2024-09-18 21:04:21+00:00'),
           ('testuser2', 22222222, -987654321, 3, '2024-09-13 08:53:49+00:00', 5, '2024-09-18 21:04:00+00:00', 6, '2024-09-18 21:04:21+00:00'),
           ('testuser3', 33333333, -987654321, 5, '2024-09-13 08:53:49+00:00', 0, NULL, 0, NULL);`
	_, err = db.Exec(insertDataQuery)
	if err != nil {
		t.Fatalf("Failed to insert data: %v", err)
	}

	type sentMessage struct {
		Text            string
		Emoji           string
		ReplyParameters string
	}

	var (
		sentMessagesMu       sync.Mutex
		sentMessages         []sentMessage
		animationUnavailable atomic.Bool
	)
	spinResults := make(chan struct{}, 3)
	waitForSpinResult := func(t *testing.T) {
		t.Helper()
		select {
		case <-spinResults:
		case <-time.After(5 * time.Second):
			t.Fatal("expected a /pen result from Telegram")
		}
	}

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/sendMessage") || strings.HasSuffix(r.URL.Path, "/sendDice") {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					return nil, err
				}
				message := sentMessage{
					Text:            r.Form.Get("text"),
					Emoji:           r.Form.Get("emoji"),
					ReplyParameters: r.Form.Get("reply_parameters"),
				}
				sentMessagesMu.Lock()
				sentMessages = append(sentMessages, message)
				sentMessagesMu.Unlock()
				if strings.Contains(message.Text, "сайз") {
					spinResults <- struct{}{}
				}
			}
			body := `{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`
			status := http.StatusOK
			switch {
			case strings.HasSuffix(r.URL.Path, "/sendMessage"):
				body = `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":-987654321,"type":"group"},"text":"ok"}}`
			case strings.HasSuffix(r.URL.Path, "/sendDice"):
				body = `{"ok":true,"result":{"message_id":2,"date":0,"chat":{"id":-987654321,"type":"group"},"dice":{"emoji":"🎰","value":1}}}`
				if animationUnavailable.Load() {
					status = http.StatusBadRequest
					body = `{"ok":false,"error_code":400,"description":"Bad Request: animation unavailable"}`
				}
			}
			return &http.Response{
				StatusCode: status,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	}

	// Создаем мок-объект бота с фиктивным токеном и кастомным transport без реального listener
	bot := newMockTelegramBot(t, client)

	// Перенаправляем логи в потокобезопасный буфер: обработчик пишет в него
	// из отдельной горутины, а подтесты периодически читают накопленные логи.
	var logBuffer synchronizedBuffer
	previousLogOutput := log.Writer()
	log.SetOutput(&logBuffer)
	t.Cleanup(func() { log.SetOutput(previousLogOutput) })

	// Создаем канал обновлений
	updates := make(chan models.Update, 1)

	// Обработчики команд
	commandHandlers := map[string]func(models.Update, *telegram.Bot, *sql.DB){
		"/pen":     handlers.HandleSpin,
		"/giga":    handlers.ChooseGiga,
		"/unh":     handlers.ChooseUnhandsome,
		"/topLen":  handlers.TopLength,
		"/topGiga": handlers.TopGiga,
		"/topUnh":  handlers.TopUnhandsome,
	}

	specificChatID := int64(-987654321)

	// Запускаем бота в отдельной горутине
	go func() {
		for update := range updates {
			if update.MyChatMember != nil { // Обработка добавления бота в чат
				handlers.HandleBotAddition(update, bot)
				continue
			}

			if update.Message != nil {
				chatID := update.Message.Chat.ID
				if chatID == specificChatID {
					// Обработка команд
					if handler, exists := commandHandlers[update.Message.Text]; exists {
						handler(update, bot, db)
					} else { // Обработка обычных сообщений
						handlers.HandlePenCommand(update, bot, db)
					}

					if klewoRe.MatchString(strings.ToLower(update.Message.Text)) {
						_, _ = bot.SendMessage(context.Background(), &telegram.SendMessageParams{ChatID: chatID, Text: update.Message.Text})
					}
				}
			}
		}
	}()

	// Тестирование регистрации нового пользователя
	t.Run("Registration", func(t *testing.T) {
		t.Log("Testing registration of a new user...")
		// Отправляем произвольное сообщение для регистрации нового пользователя
		testutils.SendMessage(t, updates, specificChatID, 44444444, "Hello")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Проверяем, что новый пользователь зарегистрирован с длиной 5 см
		testutils.CheckPenLength(t, db, 44444444, nil, 5)
		var lastUpdate sql.NullTime
		if err := db.QueryRow("SELECT pen_last_update_at FROM pens WHERE tg_pen_id = ? AND tg_chat_id = ?", 44444444, specificChatID).Scan(&lastUpdate); err != nil {
			t.Fatalf("Failed to read initial update time: %v", err)
		}
		if lastUpdate.Valid {
			t.Fatal("new user should not have a spin timestamp before the first /pen")
		}
	})

	t.Run("FirstPenCommandAfterRegistration", func(t *testing.T) {
		testutils.SendMessage(t, updates, specificChatID, 44444444, "/pen")
		waitForSpinResult(t)

		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/pen")
		if err != nil {
			t.Fatalf("Error extracting first spin info: %v", err)
		}
		testutils.CheckPenLength(t, db, 44444444, nil, penInfo.NewSize)
	})

	t.Run("KlewoEchoWithoutReply", func(t *testing.T) {
		sentMessagesMu.Lock()
		start := len(sentMessages)
		sentMessagesMu.Unlock()

		testText := "@vasya клёво"
		testutils.SendMessage(t, updates, specificChatID, 33333333, testText)
		time.Sleep(1 * time.Second)

		sentMessagesMu.Lock()
		defer sentMessagesMu.Unlock()

		for _, msg := range sentMessages[start:] {
			if msg.Text != testText {
				continue
			}
			if msg.ReplyParameters != "" {
				t.Fatalf("expected echo without reply_parameters, got %q", msg.ReplyParameters)
			}
			return
		}

		t.Fatalf("expected echo message %q to be sent", testText)
	})

	// Тестирование команды /pen и регистрации нового пользователя
	t.Run("PenCommandAndRegistration", func(t *testing.T) {
		t.Log("Testing /pen command and registration...")
		sentMessagesMu.Lock()
		start := len(sentMessages)
		sentMessagesMu.Unlock()
		// Отправляем команду /pen
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/pen")

		waitForSpinResult(t)

		// Извлекаем длину из логов
		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/pen")
		if err != nil {
			t.Fatalf("Error extracting pen info: %v", err)
		}
		penLength := penInfo.NewSize

		// Проверяем результат в базе данных
		testutils.CheckPenLength(t, db, 33333333, nil, penLength)

		sentMessagesMu.Lock()
		defer sentMessagesMu.Unlock()
		// Оба первых спина начинались с 5 см. При обмене партнёр получает эти 5 см.
		expectedSecond := int64(3)
		for _, message := range sentMessages {
			if strings.Contains(message.Text, "🔄") && strings.Contains(message.Text, "@testuser2") {
				expectedSecond = 5
			}
		}
		testutils.CheckPenLength(t, db, 11111111, nil, 5)
		testutils.CheckPenLength(t, db, 22222222, nil, expectedSecond)

		animated := false
		for _, message := range sentMessages[start:] {
			var reply models.ReplyParameters
			if json.Unmarshal([]byte(message.ReplyParameters), &reply) != nil || reply.MessageID != 1 {
				continue
			}
			if message.Emoji == "🎰" {
				animated = true
			}
			if animated && strings.Contains(message.Text, "сайз") {
				return
			}
		}
		t.Fatal("expected /pen to reply to the command with 🎰 followed by the result")
	})

	// Тестирование команды /pen в течение 4 часов
	t.Run("PenCommandWithin4Hours", func(t *testing.T) {
		t.Log("Testing /pen command within 4 hours...")
		// Отправляем команду /pen
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/pen")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Извлекаем длину из логов
		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/pen")
		if err != nil {
			t.Fatalf("Error extracting pen info: %v", err)
		}
		penLength := penInfo.NewSize

		// Проверяем результат в базе данных
		testutils.CheckPenLength(t, db, 33333333, nil, penLength)
	})

	// Тестирование команды /pen после 4 часов
	t.Run("PenCommandAfter4Hours", func(t *testing.T) {
		t.Log("Testing /pen command after 4 hours...")
		animationUnavailable.Store(true)
		defer animationUnavailable.Store(false)
		// Обновляем время последнего обновления
		testutils.ChangeData(t, db, 33333333, specificChatID, map[string]interface{}{"pen_last_update_at": time.Now().Add(-4 * time.Hour)})

		// Отправляем команду /pen
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/pen")

		waitForSpinResult(t)

		// Извлекаем длину из логов
		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/pen")
		if err != nil {
			t.Fatalf("Error extracting pen info: %v", err)
		}
		penLength := penInfo.NewSize

		// Проверяем результат в базе данных
		testutils.CheckPenLength(t, db, 33333333, nil, penLength)
	})

	// Тестирование команды /giga
	t.Run("GigaCommand", func(t *testing.T) {
		t.Log("Testing /giga command...")
		// Отправляем команду /giga
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/giga")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Извлекаем длину из логов
		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/giga")
		if err != nil {
			t.Fatalf("Error extracting pen info: %v", err)
		}
		penLength := penInfo.NewSize
		penUser := penInfo.UserID
		penChat := penInfo.ChatID

		// Проверяем результат в базе данных
		testutils.CheckPenLength(t, db, penUser, &penChat, penLength)
	})

	// Тестирование команды /unh
	t.Run("UnhCommand", func(t *testing.T) {
		t.Log("Testing /unh command...")
		// Отправляем команду /unh
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/unh")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Извлекаем длину из логов
		penInfo, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/unh")
		if err != nil {
			t.Fatalf("Error extracting pen info: %v", err)
		}
		penLength := penInfo.NewSize
		penUser := penInfo.UserID
		penChat := penInfo.ChatID

		// Проверяем результат в базе данных
		testutils.CheckPenLength(t, db, penUser, &penChat, penLength)
	})

	// Тестирование команды /topLen
	t.Run("TopLenCommand", func(t *testing.T) {
		t.Log("Testing /topLen command...")
		// Отправляем команду /topLen
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/topLen")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Проверяем, что топ-лист был отправлен
		_, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/topLen")
		if err != nil {
			t.Fatalf("Error extracting top list: %v", err)
		}
	})

	// Тестирование команды /topGiga
	t.Run("TopGigaCommand", func(t *testing.T) {
		t.Log("Testing /topGiga command...")
		// Отправляем команду /topGiga
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/topGiga")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Проверяем, что топ-лист был отправлен
		_, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/topGiga")
		if err != nil {
			t.Fatalf("Error extracting top list: %v", err)
		}
	})

	// Тестирование команды /topUnh
	t.Run("TopUnhCommand", func(t *testing.T) {
		t.Log("Testing /topUnh command...")
		// Отправляем команду /topUnh
		testutils.SendMessage(t, updates, specificChatID, 33333333, "/topUnh")

		// Даем время боту обработать команду
		time.Sleep(1 * time.Second)

		// Проверяем, что топ-лист был отправлен
		_, err := testutils.ExtractPenInfoFromLogs(t, &logBuffer, "/topUnh")
		if err != nil {
			t.Fatalf("Error extracting top list: %v", err)
		}
	})

	// Тестирование регистрации пользователя при вступлении в чат
	t.Run("UserJoinEventRegistration", func(t *testing.T) {
		t.Log("Testing user registration on join event...")
		update := models.Update{
			ID: 1,
			Message: &models.Message{
				Chat: models.Chat{
					ID: specificChatID,
				},
				From: &models.User{
					ID:       55555555,
					Username: "testuser",
				},
				NewChatMembers: []models.User{
					{
						ID:       55555555,
						Username: "testuser",
					},
				},
			},
		}

		updates <- update
		time.Sleep(1 * time.Second)

		testutils.CheckPenLength(t, db, 55555555, &specificChatID, 5)
	})

	// Тестирование отсутствия регистрации при покидании чата
	t.Run("UserLeaveEventNoRegistration", func(t *testing.T) {
		t.Log("Testing no registration on leave event...")
		update := models.Update{
			ID: 2,
			Message: &models.Message{
				Chat: models.Chat{
					ID: specificChatID,
				},
				From: &models.User{
					ID:       66666666,
					Username: "testuser",
				},
				LeftChatMember: &models.User{
					ID:       66666666,
					Username: "testuser",
				},
			},
		}

		updates <- update
		time.Sleep(1 * time.Second)

		var penLength int
		err := db.QueryRow(
			"SELECT pen_length FROM pens WHERE tg_pen_id = ? AND tg_chat_id = ?",
			66666666,
			specificChatID,
		).Scan(&penLength)

		if err == nil {
			t.Fatalf("User should not be registered on leave event")
		}
	})
}

func TestSosalRegex(t *testing.T) {
	sosalRe := regexp.MustCompile(`(?i)^(да|угу|ага|ну да|конечно|естественно|разумеется|точно|реально|всё так|все так|так|именно|верно|йеп|еп|ок|окей|yes|yep|yeah|yea|sure|ладно|допустим)\s*\?\s*$`)

	shouldMatch := []string{
		"да?", "Да?", "ДА?", "да ?", "угу?", "ага?",
		"конечно?", "ну да?", "yes?", "yep?", "yeah?",
		"ок?", "окей?", "точно?", "реально?", "так?",
		"всё так?", "все так?", "именно?", "верно?",
	}
	shouldNotMatch := []string{
		"да", "угу", "ага", "конечно", "yes",
		"да!", "да.", "привет?", "нет?", "может?",
		"да конечно?", "ну привет?", "",
	}

	for _, s := range shouldMatch {
		if !sosalRe.MatchString(strings.TrimSpace(s)) {
			t.Errorf("expected match for %q", s)
		}
	}
	for _, s := range shouldNotMatch {
		if sosalRe.MatchString(strings.TrimSpace(s)) {
			t.Errorf("expected no match for %q", s)
		}
	}
}
