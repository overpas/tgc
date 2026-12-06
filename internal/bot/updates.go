package bot

import (
	"context"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

type Message struct {
	ChatID    int64
	ThreadID  int64
	MessageID int64
	Text      string
}

type Callback struct {
	ID        string
	ChatID    int64
	ThreadID  int64
	MessageID int64
	Data      string
}

type Update struct {
	Message  *Message
	Callback *Callback
}

func (c *Client) Poll(ctx context.Context) ([]Update, error) {
	params := map[string]any{
		"offset":          c.offset,
		"timeout":         pollSeconds,
		"allowed_updates": []string{"message", "callback_query"},
	}

	result, err := c.request(ctx, "getUpdates", params, pollSeconds*time.Second+pollGrace, false)
	if err != nil {
		return nil, err
	}

	updates := make([]Update, 0)

	for _, raw := range result.List() {
		c.offset = max(c.offset, raw.Key("update_id").Int()+1)

		if update, ok := c.accept(raw); ok {
			updates = append(updates, update)
		}
	}

	return updates, nil
}

func (c *Client) accept(raw wire.Node) (Update, bool) {
	message := raw.Key("message")
	if message.Exists() {
		if message.Path("from", "id").Int() != c.ownerID {
			return Update{Message: nil, Callback: nil}, false
		}

		return Update{
			Message: &Message{
				ChatID:    message.Path("chat", "id").Int(),
				ThreadID:  message.Key("message_thread_id").Int(),
				MessageID: message.Key("message_id").Int(),
				Text:      message.Key("text").Text(),
			},
			Callback: nil,
		}, true
	}

	query := raw.Key("callback_query")
	if !query.Exists() || query.Path("from", "id").Int() != c.ownerID {
		return Update{Message: nil, Callback: nil}, false
	}

	return Update{
		Message: nil,
		Callback: &Callback{
			ID:        query.Key("id").Text(),
			ChatID:    query.Path("message", "chat", "id").Int(),
			ThreadID:  query.Path("message", "message_thread_id").Int(),
			MessageID: query.Path("message", "message_id").Int(),
			Data:      query.Key("data").Text(),
		},
	}, true
}

func Command(text string) (string, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", false
	}

	word, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	word, _, _ = strings.Cut(word, "@")

	return strings.ToLower(word), true
}
