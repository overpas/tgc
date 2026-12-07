package bot

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

const (
	methodSend        = "sendMessage"
	methodEdit        = "editMessageText"
	methodClose       = "closeForumTopic"
	methodDelete      = "deleteForumTopic"
	methodEditTopic   = "editForumTopic"
	parseFailure      = "can't parse entities"
	notModifiedAnswer = "message is not modified"
	topicUnchanged    = "topic_not_modified"
)

type delivery struct {
	chatID    int64
	threadID  int64
	messageID int64
	text      string
	formatted bool
	silent    bool
	rows      [][]Button
}

func (c *Client) closeTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodClose, params, callTimeout, retryQueued)

	return err
}

func (c *Client) deleteTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodDelete, params, callTimeout, retryQueued)

	return err
}

func (c *Client) probeTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodEditTopic, params, callTimeout, retryQueued)

	if refusedWith(err, topicUnchanged) {
		return nil
	}

	return err
}

func (c *Client) deliver(ctx context.Context, item delivery) (int64, error) {
	method := methodSend
	if item.messageID != 0 {
		method = methodEdit
	}

	result, err := c.request(ctx, method, item.params(), callTimeout, retryQueued)

	if item.formatted && refusedWith(err, parseFailure) {
		item.text = visibleText(item.text)
		item.formatted = false
		result, err = c.request(ctx, method, item.params(), callTimeout, retryQueued)
	}

	if method == methodEdit && refusedWith(err, notModifiedAnswer) {
		return item.messageID, nil
	}

	if err != nil {
		return 0, err
	}

	return result.Key("message_id").Int(), nil
}

func (d delivery) params() map[string]any {
	params := map[string]any{keyChatID: d.chatID, keyText: d.text}

	if d.formatted {
		params["parse_mode"] = "HTML"
	}

	if d.messageID != 0 {
		params["message_id"] = d.messageID
		params["reply_markup"] = map[string]any{"inline_keyboard": [][]any{}}
	} else if d.silent {
		params["disable_notification"] = true
	}

	if d.threadID != 0 && d.messageID == 0 {
		params[keyThreadID] = d.threadID
	}

	if len(d.rows) > 0 {
		params["reply_markup"] = keyboard(d.rows)
	}

	return params
}

func refusedWith(err error, phrase string) bool {
	var failure *apiError

	if !errors.As(err, &failure) {
		return false
	}

	return failure.code == http.StatusBadRequest &&
		strings.Contains(strings.ToLower(failure.description), phrase)
}
