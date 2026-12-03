package tests

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/denis1011101/super_cm_bot/app"
)

func TestAnnounceRelease(t *testing.T) {
	db := setupBotDB(t)
	const botID = int64(123456)
	const chatID = int64(-987654321)
	var messages []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := `{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"TestBot"}}`
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			if got := r.FormValue("chat_id"); got != "-987654321" {
				t.Errorf("chat_id = %q, want %d", got, chatID)
			}
			messages = append(messages, r.FormValue("text"))
			body = `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":-987654321,"type":"group"},"text":"ok"}}`
			if len(messages) == 1 {
				status = http.StatusBadRequest
				body = `{"ok":false,"error_code":400,"description":"Chat unavailable"}`
			}
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	bot := newMockTelegramBot(t, client)

	if err := app.AnnounceRelease(db, bot, botID, chatID, ""); err != nil || len(messages) != 0 {
		t.Fatalf("untagged build sent %d announcements, err = %v", len(messages), err)
	}
	if err := app.AnnounceRelease(db, bot, botID, chatID, "v1.2.0"); err == nil {
		t.Fatal("expected the first announcement to fail")
	}
	for _, tag := range []string{"v1.2.0", "v1.2.0", "v1.2.1", "v1.2.0"} {
		if err := app.AnnounceRelease(db, bot, botID, chatID, tag); err != nil {
			t.Fatalf("announce %s: %v", tag, err)
		}
	}

	const prefix = "эй писюны я обновился 🍌 вот ссылка на тег - https://github.com/denis1011101/super_cm_bot/releases/tag/"
	want := []string{prefix + "v1.2.0", prefix + "v1.2.0", prefix + "v1.2.1"}
	if !slices.Equal(messages, want) {
		t.Fatalf("announcements = %q, want %q", messages, want)
	}
}
