package bot

import (
	"context"
	"slices"
	"unicode/utf16"
)

const (
	messageLimit = 4096
	keyChatID    = "chat_id"
	keyText      = "text"
	keyThreadID  = "message_thread_id"
)

type Button struct {
	Text string
	Data string
}

func split(text string, limit int) []string {
	parts := make([]string, 0)
	rest := []rune(text)

	for {
		window := fit(rest, limit)
		if window == len(rest) {
			break
		}

		cut, skip := window, 0

		if index := lastLineBreak(rest[:window]); index > 0 {
			cut, skip = index, 1
		}

		parts = append(parts, string(rest[:cut]))
		rest = rest[cut+skip:]
	}

	return append(parts, string(rest))
}

func fit(text []rune, limit int) int {
	units := 0

	for index, r := range text {
		units += utf16.RuneLen(r)
		if units > limit {
			return index
		}
	}

	return len(text)
}

func lastLineBreak(text []rune) int {
	for index, t := range slices.Backward(text) {
		if t == '\n' {
			return index
		}
	}

	return -1
}

func keyboard(rows [][]Button) map[string]any {
	lines := make([][]map[string]string, 0, len(rows))

	for _, row := range rows {
		line := make([]map[string]string, 0, len(row))
		for _, button := range row {
			line = append(line, map[string]string{keyText: button.Text, "callback_data": button.Data})
		}

		lines = append(lines, line)
	}

	return map[string]any{"inline_keyboard": lines}
}

func (c *Client) Send(
	ctx context.Context, chatID, threadID int64, text string, rows [][]Button,
) (int64, error) {
	var last int64

	parts := split(text, messageLimit)

	for index, part := range parts {
		item := delivery{
			chatID: chatID, threadID: threadID, messageID: 0, text: part,
			formatted: false, silent: false, rows: nil,
		}

		if index == len(parts)-1 {
			item.rows = rows
		}

		id, err := c.deliver(ctx, item, retryTransient)
		if err != nil {
			return 0, err
		}

		last = id
	}

	return last, nil
}

func (c *Client) Edit(
	ctx context.Context, chatID, messageID int64, text string, rows [][]Button,
) error {
	_, err := c.deliver(ctx, delivery{
		chatID: chatID, threadID: 0, messageID: messageID, text: text,
		formatted: false, silent: false, rows: rows,
	}, retryTransient)

	return err
}

func (c *Client) Answer(ctx context.Context, callbackID, text string) error {
	params := map[string]any{"callback_query_id": callbackID}
	if text != "" {
		params[keyText] = text
	}

	_, err := c.call(ctx, "answerCallbackQuery", params)

	return err
}

func (c *Client) SetCommands(ctx context.Context, scope string, commands [][2]string) error {
	list := make([]map[string]string, 0, len(commands))
	for _, command := range commands {
		list = append(list, map[string]string{"command": command[0], "description": command[1]})
	}

	params := map[string]any{"commands": list, "scope": map[string]string{"type": scope}}
	_, err := c.call(ctx, "setMyCommands", params)

	return err
}

func (c *Client) CreateTopic(ctx context.Context, chatID int64, name string) (int64, error) {
	result, err := c.request(
		ctx, "createForumTopic", map[string]any{keyChatID: chatID, "name": name},
		callTimeout, retryNoDuplicate,
	)
	if err != nil {
		return 0, err
	}

	return result.Key(keyThreadID).Int(), nil
}

func (c *Client) RenameTopic(ctx context.Context, chatID, threadID int64, name string) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID, "name": name}
	_, err := c.call(ctx, "editForumTopic", params)

	return err
}

func (c *Client) CloseTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.call(ctx, "closeForumTopic", params)

	return err
}
