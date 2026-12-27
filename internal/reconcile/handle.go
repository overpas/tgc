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
)

const (
	noProjectsText = "No recent project found. Start an agent session in a folder " +
		"at the desk first, then send /new again."
	notRunningText = "This session is not running. Send /new in the Main chat to " +
		"start a new one."
	pausedCommandText    = "This session is paused. Write a message here to continue it."
	commandNew           = "new"
	commandList          = "list"
	commandSettings      = "settings"
	noTextNote           = "The session sent no text."
	newSessionTitle      = "New session"
	topicNameLimit       = 40
	titleLimit           = 128
	titleTextLimit       = 2000
	hashLength           = 8
	refuseMessage        = "The owner refused this."
	noLongerOpenText     = "This request is no longer open."
	onlyTextAndFilesText = "Only text and files reach the session."
	sessionEndedOutcome  = "Not answered: the session ended."
	sessionEndedReason   = "Session ended."
	allowedText          = "Allowed."
	refusedText          = "Refused."
	commandClose         = "close"
	folderPrefix         = "f:"
	allowPrefix          = "p:a:"
	refusePrefix         = "p:r:"
	checkMark            = "✓ "
	choiceClosedText     = "This choice is no longer open."
	waitingReaction      = "👀"
)

func (l *loop) handleUpdate(ctx context.Context, update bot.Update) {
	if update.Message != nil {
		l.handleMessage(ctx, *update.Message)
	}

	if update.Callback != nil {
		l.handleCallback(ctx, *update.Callback)
	}

	if update.Rename != nil {
		l.keepOwnerName(*update.Rename)
	}
}

func (l *loop) sendNotice(target topicKey, text string) {
	l.sendNoticeReceipt(target, text)
}

func (l *loop) sendNoticeReceipt(target topicKey, text string) *bot.Receipt {
	return l.sendNoticeRows(target, text, nil)
}

func (l *loop) sendNoticeRows(target topicKey, text string, rows [][]bot.Button) *bot.Receipt {
	return l.sendOutgoing(bot.Outgoing{
		ChatID: target.chatID, ThreadID: target.threadID, Text: text,
		Format: bot.FormatNotice, Urgent: false, Silent: false, ReplyTo: 0, Rows: rows,
	})
}

func (l *loop) sendMainPlain(text string) {
	l.sendOutgoing(bot.Outgoing{
		ChatID: l.mainChat(), ThreadID: 0, Text: text,
		Format: bot.FormatPlain, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
}

func (l *loop) sendOutgoing(outgoing bot.Outgoing) *bot.Receipt {
	receipt, err := l.sends.Send(outgoing)
	if err != nil {
		l.reportf("Cannot send a message: %v", err)

		return nil
	}

	return receipt
}

func (l *loop) handleMessage(ctx context.Context, message bot.Message) {
	if l.takeMirrored(message) {
		return
	}

	l.admit(ctx, message)
}

func (l *loop) admit(ctx context.Context, message bot.Message) {
	if l.absorbFiles(ctx, message) {
		return
	}

	l.routeMessage(ctx, message)
}

func (l *loop) routeMessage(ctx context.Context, message bot.Message) {
	command, isCommand := bot.Command(message.Text)
	reply := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	if isCommand {
		l.endWaitOnCommand()
	}

	if message.ChatID == l.mainChat() && l.takeSettingsValue(message) {
		return
	}

	if isCommand && command == commandSettings && l.handleSettingsCommand(message) {
		return
	}

	if isCommand && (command == commandNew || command == commandList) &&
		l.handleListOrNew(ctx, command, reply) {
		return
	}

	if message.ChatID == l.mainChat() {
		l.handleMainMessage(ctx, message, command, isCommand)

		return
	}

	live, found := l.live[reply]
	if !found {
		l.handleOutsideSession(ctx, message, command, isCommand)

		return
	}

	l.handleTopicMessage(ctx, live, message, command, isCommand)
}

func (l *loop) listsAllProjects(chatID int64) bool {
	return chatID == l.mainChat()
}

func (l *loop) handleListOrNew(ctx context.Context, command string, reply topicKey) bool {
	folder, scoped := l.projectFolder(reply.chatID)

	switch {
	case !scoped && !l.listsAllProjects(reply.chatID):
		return false
	case !scoped && command == commandNew:
		l.showFolders(reply)
	case !scoped:
		l.showList(reply, "")
	case command == commandList:
		l.showList(reply, folder)
	default:
		_, err := os.Stat(folder)
		if err != nil {
			l.sendNotice(reply, folderGoneText(folder))

			return true
		}

		l.startSession(ctx, folder, reply)
	}

	return true
}

func folderGoneText(folder string) string {
	return "The folder " + folder + " no longer exists."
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
		l.sendNotice(topicKey{chatID: message.ChatID, threadID: message.ThreadID}, onlyTextAndFilesText)
	case isCommand && command == commandClose:
		l.closeSession(live, sessionEndedReason, l.openAtDeskRows(live.id, live.key))
	case isCommand && command == commandStop:
		l.stopTurn(live)
	case isCommand && command == commandDesk:
		l.openAtDesk(ctx, live.key, 0)
	case isCommand && isPicker:
		l.showPicker(live.key, live.session, setting, commandArgs(message.Text))
	default:
		l.handleFreeText(live, message.ID, plainPrompt(message.Text))
	}
}

func (l *loop) handleFreeText(live *liveSession, messageID int64, prompt sessionPrompt) {
	if !l.answerWithText(live, prompt.text) {
		l.prompt(live, messageID, prompt)
	}
}

func (l *loop) handleOutsideSession(
	ctx context.Context, message bot.Message, command string, isCommand bool,
) {
	if !l.inGroupChat(message.ChatID) {
		return
	}

	if message.ThreadID == 0 {
		if isCommand && isTopicCommand(command) {
			l.sendNotice(topicKey{chatID: message.ChatID, threadID: 0}, onlyTopicText(command))
		}

		return
	}

	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	route := l.promptRoute(ctx, topic, message.ID)

	switch route.kind {
	case routeEnded:
		l.handleEndedMessage(ctx, message, route, command, isCommand)
	case routeDesk:
		l.handleDeskMessage(message, route, command, isCommand)
	case routePaused:
		l.handlePausedMessage(ctx, message, route, command, isCommand)
	case routeNone, routeLive:
		l.refuse(topic, route)
	}
}

func (l *loop) handlePausedMessage(
	ctx context.Context, message bot.Message, route promptRoute, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case message.Text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case isCommand && command == commandClose:
		l.endRecorded(
			route.session.ChatID, route.session.ThreadID, route.session.ID, sessionEndedReason,
			l.openAtDeskRows(route.session.ID, topic),
		)
	case isCommand && command == commandDesk:
		l.openAtDesk(ctx, topic, 0)
	case isCommand:
		l.sendNotice(topic, pausedCommandText)
	default:
		route.deliver(plainPrompt(message.Text))
	}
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
		{commandDesk, "Open this session at the desk"},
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
	chats := make([]int64, 0, len(l.state.Projects))
	for _, project := range l.state.Projects {
		chats = append(chats, provision.BotChatID(project.Group.ChannelID))
	}

	return chats
}

func folderHash(folder string) string {
	sum := sha256.Sum256([]byte(folder))

	return hex.EncodeToString(sum[:])[:hashLength]
}

func (l *loop) showFolders(reply topicKey) {
	folders, err := owned.RecentFolders(l.options.Home, l.settings.inUse.Folders)
	if err != nil {
		l.sendNotice(reply, "Cannot read the recent projects: "+err.Error())

		return
	}

	if len(folders) == 0 {
		l.sendNotice(reply, noProjectsText)

		return
	}

	labels := folderLabels(folders)
	rows := make([][]bot.Button, 0, len(folders))

	for _, folder := range folders {
		rows = append(rows, []bot.Button{{Text: labels[folder], Data: folderPrefix + folderHash(folder)}})
	}

	_, err = l.sends.Send(bot.Outgoing{
		ChatID: reply.chatID, ThreadID: reply.threadID, Text: "Recent projects:",
		Format: bot.FormatPlain,
		Urgent: false, Silent: false, ReplyTo: 0, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send the folder list: %v", err)
	}
}

func folderLabels(folders []string) map[string]string {
	counts := map[string]int{}
	for _, folder := range folders {
		counts[filepath.Base(folder)]++
	}

	labels := make(map[string]string, len(folders))

	for _, folder := range folders {
		label := filepath.Base(folder)
		if counts[label] > 1 {
			label = filepath.Join(filepath.Base(filepath.Dir(folder)), label)
		}

		labels[folder] = label
	}

	return labels
}

func (l *loop) handleCallback(ctx context.Context, callback bot.Callback) {
	l.endWaitOnForeignTap(callback)

	switch {
	case strings.HasPrefix(callback.Data, folderPrefix):
		l.answer(ctx, callback.ID, "")

		reply := topicKey{chatID: callback.ChatID, threadID: callback.ThreadID}

		hash := strings.TrimPrefix(callback.Data, folderPrefix)

		folder, failure := l.findFolder(
			func(folder string) bool { return folderHash(folder) == hash }, reply,
		)
		if failure == "" {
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
	case strings.HasPrefix(callback.Data, settingsPrefix):
		l.tapSettings(ctx, callback)
	case strings.HasPrefix(callback.Data, openAtDeskPrefix):
		l.tapOpenAtDesk(ctx, callback)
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

func verdictOf(allow bool) (string, string) {
	if allow {
		return allowedText, ""
	}

	return refusedText, refuseMessage
}

func (l *loop) answerRequest(
	ctx context.Context, callback bot.Callback, requestKey string, allow bool,
) {
	asked, isDesk := l.desks.permissions[requestKey]
	if isDesk {
		l.tapDeskPermission(ctx, callback, asked, allow)

		return
	}

	request, found := l.pending[requestKey]
	if !found {
		l.answer(ctx, callback.ID, noLongerOpenText)

		return
	}

	verdict, reason := verdictOf(allow)

	var err error

	if allow {
		err = request.live.session.Allow(request.requestID)
	} else {
		err = request.live.session.Refuse(request.requestID, reason)
	}

	if err != nil {
		l.answer(ctx, callback.ID, noLongerOpenText)

		l.settleRequest(request, outcomeOf(err))

		return
	}

	l.answer(ctx, callback.ID, verdict)

	l.settleRequest(request, verdict)
}

func (l *loop) prompt(live *liveSession, messageID int64, prompt sessionPrompt) {
	first := !live.named
	if first {
		live.named = true

		l.renameTopic(live, prompt.title)
	}

	if live.busy {
		live.queue = append(live.queue, queuedPrompt{prompt: prompt, messageID: messageID})

		l.markWaitingMessage(live.key, messageID)

		return
	}

	if l.deliver(live, prompt) && first {
		l.requestTitle(live, prompt)
	}
}

func (l *loop) requestTitle(live *liveSession, prompt sessionPrompt) {
	found := l.record(live.id)
	if !l.settings.inUse.ReadableTitles || found != nil && found.OwnerNamed {
		return
	}

	words, _ := splitPrompt(prompt.title)

	text := strings.TrimSpace(words)
	if text == "" {
		return
	}

	err := live.session.RequestTitle(truncate(text, titleTextLimit))
	if err != nil {
		l.reportf("Cannot ask for a title: %v", err)
	}
}

func (l *loop) applyTitle(live *liveSession, title string) {
	name := cleanTopicName(title)
	if name != "" {
		l.setTopicName(live.id, live.key, name)
	}
}

func (l *loop) markWaitingMessage(topic topicKey, messageID int64) {
	if messageID == 0 {
		return
	}

	err := l.sends.SetReaction(topic.chatID, messageID, waitingReaction)
	if err != nil {
		l.reportf("Cannot mark a waiting message: %v", err)
	}
}

func (l *loop) unmarkWaitingMessage(topic topicKey, messageID int64) {
	if messageID == 0 {
		return
	}

	err := l.sends.ClearReaction(topic.chatID, messageID)
	if err != nil {
		l.reportf("Cannot unmark a waiting message: %v", err)
	}
}

func (l *loop) dropQueue(live *liveSession) {
	for _, queued := range live.queue {
		l.unmarkWaitingMessage(live.key, queued.messageID)
	}

	live.dropped += len(live.queue)
	live.queue = nil
}

func (l *loop) renameTopic(live *liveSession, text string) {
	name := nameFromPrompt(text)
	if name == "" {
		return
	}

	l.setTopicName(live.id, live.key, name)
}

func (l *loop) setTopicName(sessionID string, topic topicKey, name string) {
	if found := l.record(sessionID); found != nil && found.OwnerNamed {
		return
	}

	err := l.sends.RenameTopic(topic.chatID, topic.threadID, name, func(err error) {
		if err != nil {
			return
		}

		l.post(func() { l.finishRename(sessionID, topic, name) })
	})
	if err != nil {
		l.reportf("Cannot rename the topic: %v", err)
	}
}

func (l *loop) finishRename(sessionID string, topic topicKey, name string) {
	found := l.record(sessionID)

	switch {
	case found == nil:
	case !found.OwnerNamed:
		found.TopicName = name

		l.saveState()
	case found.TopicName != name:
		err := l.sends.RenameTopic(topic.chatID, topic.threadID, found.TopicName, nil)
		if err != nil {
			l.reportf("Cannot rename the topic: %v", err)
		}
	}
}

func (l *loop) keepOwnerName(rename bot.TopicRename) {
	if rename.Name == "" {
		return
	}

	named := false

	for index := range l.state.Sessions {
		found := &l.state.Sessions[index]
		if found.ChatID == rename.ChatID && found.ThreadID == rename.ThreadID {
			found.TopicName = rename.Name
			found.OwnerNamed = true
			named = true
		}
	}

	if named {
		l.saveState()
	}
}

func (l *loop) deliver(live *liveSession, prompt sessionPrompt) bool {
	err := live.session.Send(prompt.text)
	if err != nil {
		l.sendNotice(live.key, "Cannot reach the session: "+err.Error())

		return false
	}

	l.markPrompted(live.id)

	live.busy = true
	live.changed = time.Now()
	live.turns++
	live.turn = newTurn(live.turns, stopRows(live.key, live.turns))
	live.turn.origin = prompt.origin

	l.showProgress(live.turn, live.key, bot.ProgressWorking)

	return true
}

func truncate(text string, limit int) string {
	runes := []rune(text)

	return string(runes[:min(len(runes), limit)])
}

func nameFromPrompt(text string) string {
	words, firstFile := splitPrompt(text)

	name := truncate(strings.Join(strings.Fields(words), " "), topicNameLimit)
	if name == "" {
		name = truncate(firstFile, topicNameLimit)
	}

	return name
}

func splitPrompt(text string) (string, string) {
	var (
		caption []string
		first   string
	)

	for line := range strings.SplitSeq(text, "\n") {
		path, isFile := strings.CutPrefix(line, fileLinePrefix)
		path, closed := strings.CutSuffix(path, fileLineSuffix)

		if !isFile || !closed {
			caption = append(caption, line)

			continue
		}

		if first == "" {
			first = filepath.Base(path)
		}
	}

	return strings.Join(caption, "\n"), first
}

func cleanTopicName(text string) string {
	return truncate(strings.Join(strings.Fields(text), " "), titleLimit)
}

func folderTitle(folder string) string {
	return cleanTopicName(filepath.Base(folder))
}

func topicLink(chatID, threadID int64) string {
	return "https://t.me/c/" + strconv.FormatInt(provision.ChannelID(chatID), 10) + "/" +
		strconv.FormatInt(threadID, 10)
}

func resumeNote(reason, folder, sessionID string) string {
	return reason + " To continue at the desk: " + owned.ResumeCommand(folder, sessionID) +
		". Or write here to continue it from Telegram."
}

func (l *loop) mainChat() int64 {
	return l.state.OwnerID
}

func (l *loop) mainTopic() topicKey {
	return topicKey{chatID: l.mainChat(), threadID: 0}
}

func (l *loop) inGroupChat(chatID int64) bool {
	return slices.Contains(l.groupChats(), chatID)
}
