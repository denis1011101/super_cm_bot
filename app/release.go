package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	telegram "github.com/go-telegram/bot"
)

// AnnounceRelease posts once per bot, chat and release tag. The transaction
// keeps concurrent starts from both sending and rolls back if Telegram fails.
func AnnounceRelease(db *sql.DB, bot *telegram.Bot, botID, chatID int64, tag string) error {
	if tag == "" {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin release announcement: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.Exec(`
		INSERT INTO release_announcements (bot_id, chat_id, tag)
		VALUES (?, ?, ?) ON CONFLICT (bot_id, chat_id, tag) DO NOTHING`, botID, chatID, tag)
	if err != nil {
		return fmt.Errorf("record release tag %s: %w", tag, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check release tag %s: %w", tag, err)
	}
	if inserted == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	text := "эй писюны я обновился 🍌 вот ссылка на тег - https://github.com/denis1011101/super_cm_bot/releases/tag/" + url.PathEscape(tag)
	if _, err := bot.SendMessage(ctx, &telegram.SendMessageParams{ChatID: chatID, Text: text}); err != nil {
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			// Telegram request URLs contain the bot token.
			err = requestErr.Err
		}
		return fmt.Errorf("send release %s announcement: %w", tag, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit release %s announcement: %w", tag, err)
	}
	return nil
}
