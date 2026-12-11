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

	// Получение текущего размера пениса пользователя
	pen, err := app.GetUserPen(db, userID, chatID)
	if err != nil {
		log.Printf("Error querying pen size: %v", err)
		return
	}

	log.Printf("Current pen size for tg_pen_id %d in chat_id %d: %d", userID, chatID, pen.Size)

	// Проверка времени последнего обновления
	shouldReturn := checkIsSpinNotLegal(pen.LastUpdateTime)
	if shouldReturn {
		app.SendMessage(chatID, "Могу только по губам поводить. Приходи позже...", bot, update.Message.ID)
		return
	}

	// Выполнение спина
	result := app.SpinPenSize(pen)
	log.Printf("Spin result: %+v", result)

	holiday := app.HolidayAt(time.Now())
	if result.ResultType != "RESET" {
		if multiplier := holiday.SpinMultiplier(); multiplier > 1 {
			result.Size *= multiplier
			log.Printf("Holiday multiplier applied to /pen: x%d (delta=%d)", multiplier, result.Size)
		}
	}

	// Обновление размера  и времени последнего обновления в базе данных
	newSize := pen.Size + result.Size
	if err := app.UpdateUserPen(db, userID, chatID, newSize); err != nil {
		log.Printf("Error updating pen size: %v", err)
		return
	}
	log.Printf("Updated pen size: %d", newSize)

	//Отправка ответного сообщения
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
	case "RESET":
		responseText = fmt.Sprintf("Теперь ты просто пезда. %s: %d см", sizeLabel, newSize)
	case "ZERO":
		responseText = fmt.Sprintf("Чеееел... у тебя 0 см прибавилось. %s: %d см", sizeLabel, newSize)
	}
	if holiday == app.Christmas {
		responseText = "🎁 " + responseText
	}

	log.Printf("Response text: %s", responseText)
	go sendSpinResult(bot, update.Message, responseText)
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
