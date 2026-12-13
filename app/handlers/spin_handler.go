package handlers

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/denis1011101/super_cm_bot/app"
	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func HandleSpin(update models.Update, bot *telegram.Bot, db *sql.DB) {
	userID := update.Message.From.ID
	chatID := update.Message.Chat.ID

	// Проверка наличия пользователя в базе данных
	exists, err := app.UserExists(db, userID, chatID)
	if err != nil {
		log.Printf("Error checking if user exists: %v", err)
		return
	}

	if !exists {
		// Регистрация пользователя, если он не найден в базе данных
		log.Printf("User not found in database, registering: %v", userID)
		registerBot(update, bot, db, true)
	}

	responseText, err := spinPen(db, userID, chatID, app.HolidayAt(time.Now()), app.SpinPenSize)
	if err != nil {
		log.Printf("Error spinning pen: %v", err)
		return
	}
	if responseText == "" {
		app.SendMessage(chatID, "Могу только по губам поводить. Приходи позже...", bot, update.Message.ID)
		return
	}
	log.Printf("Response text: %s", responseText)
	go sendSpinResult(bot, update.Message, responseText)
}

func spinPen(db *sql.DB, userID, chatID int64, holiday app.Holiday, spin func(app.Pen) app.SpinpenResult) (string, error) {
	// /giga и /unh тоже меняют размеры. Не даём им затереть результат обмена.
	selectionMu.Lock()
	defer selectionMu.Unlock()

	pen, err := app.GetUserPen(db, userID, chatID)
	if err != nil {
		return "", err
	}
	if checkIsSpinNotLegal(pen.LastUpdateTime) {
		return "", nil
	}

	result := spin(pen)
	var partner app.Member
	var newSize int
	if result.ResultType == "SWAP" {
		partner, newSize, err = app.SwapUserPen(db, userID, chatID, pen.Size)
		if err == sql.ErrNoRows {
			result = app.SpinRegularPenSize()
		} else if err != nil {
			return "", err
		}
	}
	if result.ResultType != "SWAP" {
		if result.ResultType != "RESET" {
			result.Size *= holiday.SpinMultiplier()
		}
		newSize = pen.Size + result.Size
		if err := app.UpdateUserPen(db, userID, chatID, newSize); err != nil {
			return "", err
		}
	}
	log.Printf("Spin result for %d in chat %d: %+v", userID, chatID, result)
	log.Printf("Updated pen size: %d", newSize)

	sizeLabel := "Твой сайз"
	switch holiday {
	case app.Christmas:
		sizeLabel = "Твой рождественский сайз"
	case app.NewYear:
		sizeLabel = "Твой новогодний сайз"
	}

	var responseText string
	switch result.ResultType {
	case "ADD":
		switch result.Size {
		case 1:
			responseText = fmt.Sprintf("+1 и все. %s: %d см", sizeLabel, newSize)
		case 2:
			responseText = fmt.Sprintf("+2 это уже лучше чем +1 🤡 %s: %d см", sizeLabel, newSize)
		case 3:
			responseText = fmt.Sprintf("+3 на повышение идешь?🍆 %s: %d см", sizeLabel, newSize)
		case 4:
			responseText = fmt.Sprintf("+4 воу чел! Я смотрю ты подходишь к делу серьезно 😎 %s: %d см", sizeLabel, newSize)
		case 5:
			responseText = fmt.Sprintf("Это RAMPAGE🔥 +5 АУФ волчара 🐺 %s: %d см", sizeLabel, newSize)
		default:
			// Обработка больших прибавок (например из-за множителя)
			responseText = fmt.Sprintf("+%d это охуенно! %s: %d см", result.Size, sizeLabel, newSize)
		}
	case "DIFF":
		switch result.Size {
		case -1:
			responseText = fmt.Sprintf("-1 ты чё, пидр? Да я шучу. %s: %d см", sizeLabel, newSize)
		case -2:
			responseText = fmt.Sprintf("-2 не велика потеря, бро 🥸 %s: %d см", sizeLabel, newSize)
		case -3:
			responseText = fmt.Sprintf("-3 это хуже чем +1 🤡 %s: %d см", sizeLabel, newSize)
		case -4:
			responseText = fmt.Sprintf("-4 не переживай, до свадьбы отрастет 🤥 %s: %d см", sizeLabel, newSize)
		case -5:
			responseText = fmt.Sprintf("У тебя -5, петушара🐓 И я не шучу. %s: %d см", sizeLabel, newSize)
		default:
			// Обработка больших потерь
			responseText = fmt.Sprintf("%d — серьёзный удар, но ты всё ещё в игре. %s: %d см", result.Size, sizeLabel, newSize)
		}
	case "SWAP":
		name := "@" + partner.Name
		if partner.Name == "" {
			name = fmt.Sprintf("игрок %d", partner.ID)
		}
		responseText = fmt.Sprintf("🔄 Обмен сантиметрами! %s: %d см. %s забирает твои %d см", sizeLabel, newSize, name, pen.Size)
	case "RESET":
		responseText = fmt.Sprintf("Теперь ты просто пезда. %s: %d см", sizeLabel, newSize)
	case "ZERO":
		responseText = fmt.Sprintf("Чеееел... у тебя 0 см прибавилось. %s: %d см", sizeLabel, newSize)
	}
	if holiday == app.Christmas {
		responseText = "🎁 " + responseText
	}

	return responseText, nil
}

func sendSpinResult(bot *telegram.Bot, command *models.Message, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	animation, err := bot.SendDice(ctx, &telegram.SendDiceParams{
		ChatID:              command.Chat.ID,
		MessageThreadID:     command.MessageThreadID,
		Emoji:               "🎰",
		DisableNotification: true,
		ReplyParameters:     &models.ReplyParameters{MessageID: command.ID},
	})
	cancel()
	if err != nil {
		log.Printf("Send /pen animation: %v", err)
	} else if animation.ID > 0 {
		time.Sleep(2 * time.Second)
	}
	app.SendMessage(command.Chat.ID, text, bot, command.ID)
}
