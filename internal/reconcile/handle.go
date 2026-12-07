package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	helpText = "tgc starts agent sessions on your Mac.\n" +
		"Send /new to see your recent projects. Tap one to start a session in its own topic."
	noProjectsText = "No recent project found. Start an agent session in a folder " +
		"at the desk first, then send /new again."
	notRunningText      = "This session is not running. Send /new in the Main chat to start a new one."
	onlyTextText        = "Only text reaches the session."
	noTextNote          = "The session sent no text."
	newSessionTitle     = "New session"
	topicNameLimit      = 40
	groupTitleLimit     = 128
	hashLength          = 8
	refuseMessage       = "The owner refused this."
	sessionEndedOutcome = "Not answered: the session ended."
	commandClose        = "close"
	folderPrefix        = "f:"
	allowPrefix         = "p:a:"
	refusePrefix        = "p:r:"
	checkMark           = "✓ "
)

func (l *loop) handleUpdate(ctx context.Context, update bot.Update) {
	if update.Message != nil {
		l.handleMessage(ctx, *update.Message)
	}

	if update.Callback != nil {
		l.handleCallback(ctx, *update.Callback)
	}
}

func (l *loop) send(chatID, threadID int64, text string) {
	_, err := l.sends.Send(bot.Outgoing{
		ChatID: chatID, ThreadID: threadID, Text: text, Markdown: false, Urgent: false, Rows: nil,
	})
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}
}

func (l *loop) handleMessage(ctx context.Context, message bot.Message) {
	command, isCommand := bot.Command(message.Text)

	if message.ChatID == l.mainChat() {
		switch {
		case command == "new":
			l.showFolders(message.ChatID)
		case isTopicCommand(command):
			l.send(message.ChatID, 0, onlyTopicText(command))
		default:
			l.send(message.ChatID, 0, helpText)
		}

		return
	}

	live, found := l.live[topicKey{chatID: message.ChatID, threadID: message.ThreadID}]
	if !found {
		l.handleOutsideSession(message, command, isCommand)

		return
	}

	l.handleTopicMessage(ctx, live, message, command, isCommand)
}

func (l *loop) handleTopicMessage(
	ctx context.Context, live *liveSession, message bot.Message, command string, isCommand bool,
) {
	setting, isPicker := settingOf(command)

	switch {
	case message.Text == "":
		l.send(message.ChatID, message.ThreadID, onlyTextText)
	case isCommand && command == commandClose:
		l.closeSession(live, "Session ended.")
	case isCommand && command == commandStop:
		l.stopTurn(live)
	case isCommand && isPicker:
		l.showPicker(live, setting, commandArgs(message.Text))
	default:
		l.handleFreeText(ctx, live, message.Text)
	}
}

func (l *loop) handleFreeText(ctx context.Context, live *liveSession, text string) {
	if asked := oldestQuestion(l.questions, live); asked != nil {
		l.commitAnswer(asked, []string{text})

		return
	}

	if asked := oldestPlan(l.plans, live); asked != nil {
		l.revisePlan(asked, text, notApproved)

		return
	}

	l.prompt(ctx, live, text)
}

func (l *loop) handleOutsideSession(
	message bot.Message, command string, isCommand bool,
) {
	if !slices.Contains(l.groupChats(), message.ChatID) {
		return
	}

	if message.ThreadID == 0 {
		if isCommand && isTopicCommand(command) {
			l.send(message.ChatID, 0, onlyTopicText(command))
		}

		return
	}

	l.send(message.ChatID, message.ThreadID, notRunningText)
}

func topicCommands() [][2]string {
	return [][2]string{
		{commandStop, "Stop the running turn"},
		{commandMode, "Change the mode of this session"},
		{commandModel, "Change the model of this session"},
		{commandEffort, "Change the effort of this session"},
		{commandClose, "End the session of this topic"},
	}
}

func isTopicCommand(command string) bool {
	for _, entry := range topicCommands() {
		if entry[0] == command {
			return true
		}
	}

	return false
}

func onlyTopicText(command string) string {
	return "/" + command + " works only in a session topic."
}

func (l *loop) groupChats() []int64 {
	chats := make([]int64, 0, len(l.state.Projects)+1)
	for _, project := range l.state.Projects {
		chats = append(chats, provision.BotChatID(project.Group.ChannelID))
	}

	if l.state.Group.ChannelID != 0 {
		chats = append(chats, provision.BotChatID(l.state.Group.ChannelID))
	}

	return chats
}

func folderHash(folder string) string {
	sum := sha256.Sum256([]byte(folder))

	return hex.EncodeToString(sum[:])[:hashLength]
}

func (l *loop) showFolders(chatID int64) {
	folders, err := owned.RecentFolders(l.options.Home, l.options.Settings.Folders)
	if err != nil {
		l.send(chatID, 0, "Cannot read the recent projects: "+err.Error())

		return
	}

	if len(folders) == 0 {
		l.send(chatID, 0, noProjectsText)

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

	_, err = l.sends.Send(bot.Outgoing{
		ChatID: chatID, ThreadID: 0, Text: "Recent projects:", Markdown: false, Urgent: false, Rows: rows,
	})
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
	case strings.HasPrefix(callback.Data, questionPrefix):
		l.tapQuestion(ctx, callback)
	case strings.HasPrefix(callback.Data, planPrefix):
		l.tapPlan(ctx, callback)
	case strings.HasPrefix(callback.Data, stopPrefix):
		l.tapStop(ctx, callback)
	case strings.HasPrefix(callback.Data, pickerPrefix):
		l.tapPicker(ctx, callback)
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

		l.settleRequest(request, outcomeOf(err))

		return
	}

	l.answer(ctx, callback.ID, verdict)

	l.settleRequest(request, verdict)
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

	l.deliver(live, text)
}

func (l *loop) deliver(live *liveSession, text string) {
	err := live.session.Send(text)
	if err != nil {
		l.send(live.key.chatID, live.key.threadID, "Cannot reach the session: "+err.Error())

		return
	}

	live.busy = true
	live.turns++
	live.turn = newTurn(live.turns, stopRows(live.key, live.turns))
}

func truncate(text string, limit int) string {
	runes := []rune(text)

	return string(runes[:min(len(runes), limit)])
}

func topicName(text string) string {
	return truncate(strings.Join(strings.Fields(text), " "), topicNameLimit)
}

func topicLink(chatID, threadID int64) string {
	return "https://t.me/c/" + strconv.FormatInt(provision.ChannelID(chatID), 10) + "/" +
		strconv.FormatInt(threadID, 10)
}

func resumeNote(reason string, live *liveSession) string {
	return reason + " To continue at the desk: " + live.session.ResumeCommand()
}

func (l *loop) mainChat() int64 {
	return l.state.OwnerID
}
