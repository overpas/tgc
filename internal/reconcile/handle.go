package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	helpText = "tgc starts agent sessions on your Mac.\n" +
		"Send /new to see your recent projects. Tap one to start a session in its own topic."
	noProjectsText = "No recent project found. Start an agent session in a folder " +
		"at the desk first, then send /new again."
	notRunningText = "This session is not running. Send /new in the Main chat to start a new one."
	endedTopicText = "This session ended. Send /new in this group to start a new session " +
		"in this project."
	deskText = "This session is open at the desk. Close it there first, " +
		"then write here again."
	pausedCommandText   = "This session is paused. Write a message here to continue it."
	commandNew          = "new"
	commandList         = "list"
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
		case command == commandNew:
			l.showFolders(replyTarget{chatID: message.ChatID, threadID: 0})
		case command == commandList:
			l.showList(replyTarget{chatID: message.ChatID, threadID: 0}, "")
		case isTopicCommand(command):
			l.send(message.ChatID, 0, onlyTopicText(command))
		default:
			l.send(message.ChatID, 0, helpText)
		}

		return
	}

	reply := replyTarget{chatID: message.ChatID, threadID: message.ThreadID}

	if isCommand && (command == commandNew || command == commandList) &&
		l.handleListOrNew(ctx, command, reply) {
		return
	}

	live, found := l.live[topicKey{chatID: message.ChatID, threadID: message.ThreadID}]
	if !found {
		l.handleOutsideSession(ctx, message, command, isCommand)

		return
	}

	l.handleTopicMessage(ctx, live, message, command, isCommand)
}

func (l *loop) handleListOrNew(ctx context.Context, command string, reply replyTarget) bool {
	if l.state.Group.ChannelID != 0 && reply.chatID == provision.BotChatID(l.state.Group.ChannelID) {
		if command == commandNew {
			l.showFolders(reply)
		} else {
			l.showList(reply, "")
		}

		return true
	}

	folder, found := l.projectFolder(reply.chatID)
	if !found {
		return false
	}

	if command == commandList {
		l.showList(reply, folder)

		return true
	}

	_, err := os.Stat(folder)
	if err != nil {
		l.send(reply.chatID, reply.threadID, "The folder "+folder+" no longer exists.")

		return true
	}

	l.startSession(ctx, folder, reply)

	return true
}

func (l *loop) projectFolder(chatID int64) (string, bool) {
	for folder, project := range l.state.Projects {
		if provision.BotChatID(project.Group.ChannelID) == chatID {
			return folder, true
		}
	}

	return "", false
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
	ctx context.Context, message bot.Message, command string, isCommand bool,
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

	found := l.recordAt(topicKey{chatID: message.ChatID, threadID: message.ThreadID})

	switch {
	case found == nil:
		l.send(message.ChatID, message.ThreadID, notRunningText)
	case found.Status == store.StatusPaused:
		l.handlePausedMessage(ctx, *found, message, command, isCommand)
	default:
		l.send(message.ChatID, message.ThreadID, endedTopicText)
	}
}

func (l *loop) handlePausedMessage(
	ctx context.Context, paused store.Session, message bot.Message, command string, isCommand bool,
) {
	switch {
	case message.Text == "":
		l.send(message.ChatID, message.ThreadID, onlyTextText)
	case isCommand && command == commandClose:
		l.endPaused(paused)
	case isCommand:
		l.send(message.ChatID, message.ThreadID, pausedCommandText)
	default:
		l.continueSession(ctx, paused, message.Text)
	}
}

func (l *loop) endPaused(paused store.Session) {
	l.setStatus(paused.ID, store.StatusEnded)

	found := l.record(paused.ID)
	if found != nil {
		l.send(paused.ChatID, paused.ThreadID, l.endNote("Session ended.", *found))
	}

	l.closeTopic(paused.ChatID, paused.ThreadID)
}

func (l *loop) continueSession(ctx context.Context, paused store.Session, text string) {
	_, statErr := os.Stat(paused.Folder)
	if statErr != nil {
		l.send(
			paused.ChatID, paused.ThreadID,
			"Cannot continue this session: the folder "+paused.Folder+" no longer exists. "+
				"The session stays paused.",
		)

		return
	}

	if owned.OpenElsewhere(l.options.Home, paused.ID) {
		l.send(paused.ChatID, paused.ThreadID, deskText)

		return
	}

	resumed, err := owned.Resume(ctx, paused.Folder, paused.ID)
	if err != nil {
		l.send(
			paused.ChatID, paused.ThreadID,
			"Cannot continue this session: "+err.Error()+" The session stays paused.",
		)

		return
	}

	live := l.adopt(
		topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, paused.Folder, resumed, true,
	)

	found := l.record(paused.ID)
	if found != nil {
		found.Status = store.StatusOpen
		found.ProcessID = resumed.ProcessID()

		l.saveState()
	}

	l.prompt(ctx, live, text)
}

func groupCommands() [][2]string {
	return append(
		topicCommands(),
		[2]string{commandNew, "Start a session in this project"},
		[2]string{commandList, "List the sessions with their state"},
	)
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

func (l *loop) showFolders(reply replyTarget) {
	folders, err := owned.RecentFolders(l.options.Home, l.options.Settings.Folders)
	if err != nil {
		l.send(reply.chatID, reply.threadID, "Cannot read the recent projects: "+err.Error())

		return
	}

	if len(folders) == 0 {
		l.send(reply.chatID, reply.threadID, noProjectsText)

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
		ChatID: reply.chatID, ThreadID: reply.threadID, Text: "Recent projects:", Markdown: false,
		Urgent: false, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send the folder list: %v", err)
	}
}

func (l *loop) handleCallback(ctx context.Context, callback bot.Callback) {
	switch {
	case strings.HasPrefix(callback.Data, folderPrefix):
		l.answer(ctx, callback.ID, "")

		reply := replyTarget{chatID: callback.ChatID, threadID: 0}

		folder, found := l.findFolder(strings.TrimPrefix(callback.Data, folderPrefix), reply)
		if found {
			l.startSession(ctx, folder, reply)
		}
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

		l.renameTopic(ctx, live, text)
	}

	if live.busy {
		live.queue = append(live.queue, text)

		return
	}

	l.deliver(live, text)
}

func (l *loop) renameTopic(ctx context.Context, live *liveSession, text string) {
	name := topicName(text)
	if name == "" {
		return
	}

	err := l.options.Bot.RenameTopic(ctx, live.key.chatID, live.key.threadID, name)
	if err != nil {
		l.reportf("Cannot rename the topic: %v", err)

		return
	}

	found := l.record(live.id)
	if found != nil {
		found.TopicName = name

		l.saveState()
	}
}

func (l *loop) deliver(live *liveSession, text string) {
	err := live.session.Send(text)
	if err != nil {
		l.send(live.key.chatID, live.key.threadID, "Cannot reach the session: "+err.Error())

		return
	}

	live.busy = true
	live.changed = time.Now()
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

func resumeNote(reason, folder, sessionID string) string {
	return reason + " To continue at the desk: " + owned.ResumeCommand(folder, sessionID)
}

func (l *loop) mainChat() int64 {
	return l.state.OwnerID
}
