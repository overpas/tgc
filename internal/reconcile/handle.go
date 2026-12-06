package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	helpText = "tgc starts Claude Code sessions on your Mac.\n" +
		"Send /new to see your recent projects. Tap one to start a session in its own topic."
	noProjectsText = "No recent project found. Start a Claude Code session in a folder " +
		"at the desk first, then send /new again."
	notRunningText  = "This session is not running. Send /new in the Main chat to start a new one."
	onlyTextText    = "Only text reaches the session."
	closeOnlyText   = "/close works only in a session topic."
	newSessionTitle = "New session"
	topicNameLimit  = 40
	groupTitleLimit = 128
	folderListLimit = 1000
	hashLength      = 8
	refuseMessage   = "The owner refused this."
	commandClose    = "close"
	folderPrefix    = "f:"
	allowPrefix     = "p:a:"
	refusePrefix    = "p:r:"
)

func (l *loop) handleUpdate(ctx context.Context, update bot.Update) {
	if update.Message != nil {
		l.handleMessage(ctx, *update.Message)
	}

	if update.Callback != nil {
		l.handleCallback(ctx, *update.Callback)
	}
}

func (l *loop) send(ctx context.Context, chatID, threadID int64, text string) int64 {
	messageID, err := l.options.Bot.Send(ctx, chatID, threadID, text, nil)
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}

	return messageID
}

func (l *loop) handleMessage(ctx context.Context, message bot.Message) {
	command, isCommand := bot.Command(message.Text)

	if message.ChatID == l.state.OwnerID {
		switch command {
		case "new":
			l.showFolders(ctx, message.ChatID)
		case commandClose:
			l.send(ctx, message.ChatID, 0, closeOnlyText)
		default:
			l.send(ctx, message.ChatID, 0, helpText)
		}

		return
	}

	live, found := l.live[topicKey{chatID: message.ChatID, threadID: message.ThreadID}]
	if !found {
		l.handleOutsideSession(ctx, message, command, isCommand)

		return
	}

	switch {
	case message.Text == "":
		l.send(ctx, message.ChatID, message.ThreadID, onlyTextText)
	case isCommand && command == commandClose:
		l.closeSession(ctx, live, "Session ended.")
	default:
		l.prompt(ctx, live, message.Text)
	}
}

func (l *loop) handleOutsideSession(
	ctx context.Context, message bot.Message, command string, isCommand bool,
) {
	if !slices.Contains(l.projectChats(), message.ChatID) {
		return
	}

	if message.ThreadID == 0 {
		if isCommand && command == commandClose {
			l.send(ctx, message.ChatID, 0, closeOnlyText)
		}

		return
	}

	l.send(ctx, message.ChatID, message.ThreadID, notRunningText)
}

func (l *loop) projectChats() []int64 {
	chats := make([]int64, 0, len(l.state.Projects)+1)
	for _, chat := range l.state.Projects {
		chats = append(chats, chat)
	}

	if l.state.GroupID != 0 {
		chats = append(chats, provision.ChatID(l.state.GroupID))
	}

	return chats
}

func folderHash(folder string) string {
	sum := sha256.Sum256([]byte(folder))

	return hex.EncodeToString(sum[:])[:hashLength]
}

func (l *loop) showFolders(ctx context.Context, chatID int64) {
	folders, err := owned.RecentFolders(
		l.options.Home, l.options.Settings.Folders, owned.TemporaryFolders(),
	)
	if err != nil {
		l.send(ctx, chatID, 0, "Cannot read the recent projects: "+err.Error())

		return
	}

	if len(folders) == 0 {
		l.send(ctx, chatID, 0, noProjectsText)

		return
	}

	counts := map[string]int{}
	for _, folder := range folders {
		counts[filepath.Base(folder)]++
	}

	rows := make([][]bot.Button, 0, len(folders))

	for _, folder := range folders {
		label := filepath.Base(folder)
		if counts[label] > 1 {
			label = filepath.Join(filepath.Base(filepath.Dir(folder)), label)
		}

		rows = append(rows, []bot.Button{{Text: label, Data: folderPrefix + folderHash(folder)}})
	}

	_, err = l.options.Bot.Send(ctx, chatID, 0, "Recent projects:", rows)
	if err != nil {
		l.reportf("Cannot send the folder list: %v", err)
	}
}

func (l *loop) handleCallback(ctx context.Context, callback bot.Callback) {
	switch {
	case strings.HasPrefix(callback.Data, folderPrefix):
		l.answer(ctx, callback.ID, "")
		l.startSession(ctx, strings.TrimPrefix(callback.Data, folderPrefix))
	case strings.HasPrefix(callback.Data, allowPrefix):
		l.answerRequest(ctx, callback, strings.TrimPrefix(callback.Data, allowPrefix), true)
	case strings.HasPrefix(callback.Data, refusePrefix):
		l.answerRequest(ctx, callback, strings.TrimPrefix(callback.Data, refusePrefix), false)
	default:
		l.answer(ctx, callback.ID, "")
	}
}

func (l *loop) answer(ctx context.Context, callbackID, text string) {
	err := l.options.Bot.Answer(ctx, callbackID, text)
	if err != nil {
		l.reportf("Cannot answer a button tap: %v", err)
	}
}

func (l *loop) answerRequest(
	ctx context.Context, callback bot.Callback, requestKey string, allow bool,
) {
	request, found := l.pending[requestKey]
	if !found {
		l.answer(ctx, callback.ID, "This request is no longer open.")

		return
	}

	delete(l.pending, requestKey)

	verdict := "Refused."

	var err error

	if allow {
		verdict = "Allowed."
		err = request.live.session.Allow(request.requestID)
	} else {
		err = request.live.session.Refuse(request.requestID, refuseMessage)
	}

	if err != nil {
		l.answer(ctx, callback.ID, "This request is no longer open.")

		return
	}

	l.answer(ctx, callback.ID, verdict)

	err = l.options.Bot.Edit(
		ctx, callback.ChatID, request.messageID, request.text+"\n\n"+verdict, nil,
	)
	if err != nil {
		l.reportf("Cannot edit the request message: %v", err)
	}
}

func (l *loop) prompt(ctx context.Context, live *liveSession, text string) {
	if !live.named {
		live.named = true

		name := topicName(text)
		if name != "" {
			err := l.options.Bot.RenameTopic(ctx, live.key.chatID, live.key.threadID, name)
			if err != nil {
				l.reportf("Cannot rename the topic: %v", err)
			}
		}
	}

	if live.busy {
		live.queue = append(live.queue, text)

		return
	}

	l.deliver(ctx, live, text)
}

func (l *loop) deliver(ctx context.Context, live *liveSession, text string) {
	err := live.session.Send(text)
	if err != nil {
		l.send(ctx, live.key.chatID, live.key.threadID, "Cannot reach the session: "+err.Error())

		return
	}

	live.busy = true
}

func truncate(text string, limit int) string {
	runes := []rune(text)

	return string(runes[:min(len(runes), limit)])
}

func topicName(text string) string {
	return truncate(strings.Join(strings.Fields(text), " "), topicNameLimit)
}

func topicLink(chatID, threadID int64) string {
	return "https://t.me/c/" + strconv.FormatInt(provision.GroupID(chatID), 10) + "/" +
		strconv.FormatInt(threadID, 10)
}

func folderExists(folder string) bool {
	info, err := os.Stat(folder)

	return err == nil && info.IsDir()
}

func resumeNote(reason string, live *liveSession) string {
	return fmt.Sprintf(
		"%s To continue at the desk: cd %s && claude --resume %s",
		reason, live.folder, live.session.ID(),
	)
}
