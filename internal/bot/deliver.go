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
	methodReopen      = "reopenForumTopic"
	methodRename      = "editForumTopic"
	topicNotModified  = "topic_not_modified"
	repliedMissing    = "message to be replied not found"
	probeReplyID      = 2147480000
	parseFailure      = "can't parse entities"
	notModifiedAnswer = "message is not modified"
)

type delivery struct {
	chatID    int64
	threadID  int64
	messageID int64
	text      string
	formatted bool
	silent    bool
	replyTo   int64
	rows      [][]Button
}

func (c *Client) closeTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodClose, params, callTimeout, retryQueued)

	return err
}

func (c *Client) reopenTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodReopen, params, callTimeout, retryQueued)

	if refusedWith(err, topicNotModified) {
		return nil
	}

	return err
}

func (c *Client) renameTopic(ctx context.Context, chatID, threadID int64, name string) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID, keyName: name}
	_, err := c.request(ctx, methodRename, params, callTimeout, retryQueued)

	if refusedWith(err, topicNotModified) {
		return nil
	}

	return err
}

func (c *Client) deleteTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{keyChatID: chatID, keyThreadID: threadID}
	_, err := c.request(ctx, methodDelete, params, callTimeout, retryQueued)

	return err
}

func (c *Client) probeTopic(ctx context.Context, chatID, threadID int64) error {
	params := map[string]any{
		keyChatID:              chatID,
		keyThreadID:            threadID,
		keyText:                "probe",
		"disable_notification": true,
		"reply_parameters": map[string]any{
			"message_id":                  probeReplyID,
			"allow_sending_without_reply": false,
		},
	}

	_, err := c.request(ctx, methodSend, params, callTimeout, retryQueued)

	switch {
	case err == nil:
		return ErrProbePosted
	case refusedWith(err, repliedMissing):
		return nil
	}

	return err
}

func (c *Client) createTopic(ctx context.Context, chatID int64, name string) (int64, error) {
	return c.createTopicWith(ctx, chatID, name, retryQueuedNoDuplicate)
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

	if d.replyTo != 0 && d.messageID == 0 {
		params["reply_parameters"] = map[string]any{
			"message_id": d.replyTo, "allow_sending_without_reply": true,
		}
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
