package tests

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/denis1011101/super_cm_bot/app"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func TestAnnounceRelease(t *testing.T) {
	db := setupBotDB(t)
	const chatID = int64(-987654321)
	var messages []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := `{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"TestBot"}}`
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			if err := r.ParseForm(); err != nil {
				return nil, err
			}
			if got := r.Form.Get("chat_id"); got != "-987654321" {
				t.Errorf("chat_id = %q, want %d", got, chatID)
			}
			messages = append(messages, r.Form.Get("text"))
			body = `{"ok":true,"result":{"message_id":1}}`
			if len(messages) == 1 {
				status = http.StatusBadRequest
				body = `{"ok":false,"error_code":400,"description":"Chat unavailable"}`
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	bot, err := tgbotapi.NewBotAPIWithClient("fake-token", "https://telegram.test/bot%s/%s", client)
	if err != nil {
		t.Fatal(err)
	}

	if err := app.AnnounceRelease(db, bot, chatID, ""); err != nil || len(messages) != 0 {
		t.Fatalf("untagged build sent %d announcements, err = %v", len(messages), err)
	}
	if err := app.AnnounceRelease(db, bot, chatID, "v1.2.0"); err == nil {
		t.Fatal("expected the first announcement to fail")
	}
	for _, tag := range []string{"v1.2.0", "v1.2.0", "v1.2.1", "v1.2.0"} {
		if err := app.AnnounceRelease(db, bot, chatID, tag); err != nil {
			t.Fatalf("announce %s: %v", tag, err)
		}
	}

	const prefix = "эй писюны я обновился 🍌 вот ссылка на тег - https://github.com/denis1011101/super_cm_bot/releases/tag/"
	want := []string{prefix + "v1.2.0", prefix + "v1.2.0", prefix + "v1.2.1"}
	if !slices.Equal(messages, want) {
		t.Fatalf("announcements = %q, want %q", messages, want)
	}
}
