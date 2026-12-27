package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	methodSend          = "sendMessage"
	methodEdit          = "editMessageText"
	methodClose         = "closeForumTopic"
	methodDelete        = "deleteForumTopic"
	methodReopen        = "reopenForumTopic"
	methodRename        = "editForumTopic"
	methodReact         = "setMessageReaction"
	methodMarkup        = "editMessageReplyMarkup"
	methodPin           = "pinChatMessage"
	methodDeleteMessage = "deleteMessage"
	deleteMissing       = "message to delete not found"
	editMissing         = "message to edit not found"
	topicNotModified    = "topic_not_modified"
	repliedMissing      = "message to be replied not found"
	probeReplyID        = 2147480000
	parseFailure        = "can't parse entities"
	notModifiedAnswer   = "message is not modified"
	methodPhoto         = "sendPhoto"
	methodDocument      = "sendDocument"
	methodVoice         = "sendVoice"
	fieldPhoto          = "photo"
	fieldDocument       = "document"
	fieldVoice          = "voice"
	captionLimit        = 1024
	photoRefusal        = "photo"
	uploadTimeout       = 10 * time.Minute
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

func (c *Client) react(ctx context.Context, chatID, messageID int64, emoji string) error {
	reaction := []map[string]string{}
	if emoji != "" {
		reaction = append(reaction, map[string]string{"type": "emoji", "emoji": emoji})
	}

	params := map[string]any{keyChatID: chatID, keyMessageID: messageID, "reaction": reaction}
	_, err := c.request(ctx, methodReact, params, callTimeout, retryQueued)

	return err
}

func (c *Client) clearButtons(ctx context.Context, chatID, messageID int64) error {
	params := map[string]any{
		keyChatID: chatID, keyMessageID: messageID,
		keyMarkup: keyboard(nil),
	}

	_, err := c.request(ctx, methodMarkup, params, callTimeout, retryQueued)

	if refusedWith(err, notModifiedAnswer) || refusedWith(err, editMissing) {
		return nil
	}

	return err
}

func (c *Client) pin(ctx context.Context, chatID, messageID int64) error {
	params := map[string]any{
		keyChatID: chatID, keyMessageID: messageID, "disable_notification": true,
	}
	_, err := c.request(ctx, methodPin, params, callTimeout, retryQueued)

	return err
}

func (c *Client) deleteMessage(ctx context.Context, chatID, messageID int64) error {
	params := map[string]any{keyChatID: chatID, keyMessageID: messageID}
	_, err := c.request(ctx, methodDeleteMessage, params, callTimeout, retryQueued)

	if refusedWith(err, deleteMissing) {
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
		params[keyMarkup] = keyboard(nil)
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
		params[keyMarkup] = keyboard(d.rows)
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

type fileKind int

const (
	filePhoto fileKind = iota
	fileDocument
	fileVoice
)

func (k fileKind) target() (string, string) {
	switch k {
	case filePhoto:
		return methodPhoto, fieldPhoto
	case fileVoice:
		return methodVoice, fieldVoice
	case fileDocument:
	}

	return methodDocument, fieldDocument
}

type outgoingFile struct {
	path    string
	caption string
	kind    fileKind
}

func (c *Client) upload(
	ctx context.Context, chatID, threadID int64, file outgoingFile,
) (int64, error) {
	data, err := os.ReadFile(file.path)
	if err != nil {
		return 0, fmt.Errorf("read the file: %w", err)
	}

	result, err := c.sendFile(ctx, chatID, threadID, file, data)
	if file.kind == filePhoto && refusedWith(err, photoRefusal) {
		file.kind = fileDocument
		result, err = c.sendFile(ctx, chatID, threadID, file, data)
	}

	if err != nil {
		return 0, err
	}

	return result, nil
}

func (c *Client) sendFile(
	ctx context.Context, chatID, threadID int64, file outgoingFile, content []byte,
) (int64, error) {
	method, field := file.kind.target()

	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	fields := map[string]string{keyChatID: strconv.FormatInt(chatID, 10)}
	if threadID != 0 {
		fields[keyThreadID] = strconv.FormatInt(threadID, 10)
	}

	if file.caption != "" {
		fields["caption"] = cutCaption(file.caption)
	}

	for name, value := range fields {
		err := form.WriteField(name, value)
		if err != nil {
			return 0, fmt.Errorf("build %s: %w", method, err)
		}
	}

	part, err := form.CreateFormFile(field, filepath.Base(file.path))
	if err == nil {
		_, err = part.Write(content)
	}

	if err == nil {
		err = form.Close()
	}

	if err != nil {
		return 0, fmt.Errorf("build %s: %w", method, err)
	}

	result, err := c.post(
		ctx, method, payload{body: body.Bytes(), contentType: form.FormDataContentType()},
		uploadTimeout, retryQueuedNoDuplicate,
	)
	if err != nil {
		return 0, err
	}

	return result.Key("message_id").Int(), nil
}

func cutCaption(caption string) string {
	runes := []rune(caption)

	return string(runes[:fit(runes, captionLimit)])
}
