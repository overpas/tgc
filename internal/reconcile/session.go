package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func (l *loop) startSession(ctx context.Context, folder string, reply topicKey) *liveSession {
	sessionID, err := owned.NewID()
	if err != nil {
		l.sendNotice(reply, "Cannot start the session: "+err.Error())

		return nil
	}

	chatID, threadID, err := l.newTopic(ctx, folder, newSessionTitle)
	if err != nil {
		l.sendNotice(reply, "Cannot make the topic: "+err.Error())

		return nil
	}

	topic := topicKey{chatID: chatID, threadID: threadID}

	live, err := l.launchSession(ctx, newRecord(sessionID, folder, topic, newSessionTitle))
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}

		failure := "Cannot start the session: " + err.Error()

		l.sendNotice(topic, failure)
		l.closeTopic(chatID, threadID)
		l.sendNotice(reply, failure)

		return nil
	}

	l.sendNotice(reply, "Session started: "+topicLink(chatID, threadID))

	return live
}

func newRecord(sessionID, folder string, topic topicKey, name string) store.Session {
	return store.Session{
		ID: sessionID, Folder: folder, ChatID: topic.chatID, ThreadID: topic.threadID,
		TopicName: name, Status: store.StatusOpen, StartedAt: time.Now(), EndedAt: time.Time{},
		ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: false,
		ConversationID: "", WorkFolder: "", OwnerNamed: false,
	}
}

func (l *loop) launchSession(ctx context.Context, record store.Session) (*liveSession, error) {
	l.state.Sessions = append(l.state.Sessions, record)
	l.saveState()

	result := l.startNew(ctx, record.Folder, record.ID)
	if result.err != nil {
		if ctx.Err() == nil {
			l.forget(record.ID)
		}

		return nil, result.err
	}

	topic := topicKey{chatID: record.ChatID, threadID: record.ThreadID}
	started := result.session
	live := l.adopt(topic, started, false)
	l.markRunning(record.ID, started.ProcessID())

	l.sendNotice(
		topic,
		"Session in "+record.Folder+".\nWrite a message here to talk to the session.\n"+
			settingsLine(started),
	)

	return live, nil
}

func (l *loop) adopt(key topicKey, started runningSession, named bool) *liveSession {
	live := &liveSession{
		key:     key,
		id:      started.ID(),
		changed: time.Now(),
		session: started,
		named:   named,
		busy:    false,
		closing: false,
		queue:   nil,
		turn:    nil,
		turns:   0,
		dropped: 0,

		openAtTurnEnd: nil,
	}
	l.live[key] = live
	l.openings.take(key)

	l.forwarders.Go(func() { l.forward(live) })

	return live
}

func (l *loop) findFolder(
	match func(folder string) bool, reply topicKey,
) (string, string) {
	folder, err := owned.FindFolder(l.options.Home, match)

	var failure string

	switch {
	case errors.Is(err, owned.ErrFolderGone):
		failure = folderGoneText(folder)
	case errors.Is(err, owned.ErrFolderUnknown):
		failure = "This project is not in the recent list. Send /new again."
	case err != nil:
		failure = "Cannot read the recent projects: " + err.Error()
	default:
		return folder, ""
	}

	l.sendNotice(reply, failure)

	return "", failure
}

func (l *loop) forward(live *liveSession) {
	for event := range live.session.Events() {
		select {
		case l.inbox <- sessionEvent{live: live, event: event}:
		case <-l.quit:
		}
	}
}

func (l *loop) newTopic(ctx context.Context, folder, name string) (int64, int64, error) {
	chatID, err := l.groupFor(ctx, folder)
	if err != nil {
		return 0, 0, err
	}

	threadID, err := l.options.Bot.CreateTopic(ctx, chatID, name)

	if errors.Is(err, bot.ErrChatGone) {
		l.replaceGroup(folder, chatID)

		chatID, err = l.groupFor(ctx, folder)
		if err != nil {
			return 0, 0, err
		}

		threadID, err = l.options.Bot.CreateTopic(ctx, chatID, name)
	}

	if err != nil {
		return 0, 0, fmt.Errorf("create the topic: %w", err)
	}

	return chatID, threadID, nil
}

func (l *loop) replaceGroup(folder string, goneChat int64) {
	l.dropChat(goneChat)

	if provision.BotChatID(l.state.Projects[folder].Group.ChannelID) == goneChat {
		delete(l.state.Projects, folder)
	}
}

func (l *loop) groupFor(ctx context.Context, folder string) (int64, error) {
	project := l.state.Projects[folder]

	spec := provision.GroupSpec{
		Title:    folderTitle(folder),
		About:    folder,
		Forum:    true,
		BotAdmin: true,
	}

	group, err := provision.EnsureGroup(
		ctx, l.options.Account, project.Group, spec, l.state.BotUserName,
		func(progress store.Group) error {
			project.Group = progress

			return l.saveProject(folder, project)
		},
	)
	project.Group = group

	if err != nil {
		return 0, fmt.Errorf("prepare the group: %w", err)
	}

	if !project.Linked {
		err := l.options.Account.Link(
			ctx, l.state.CommunityChannelID, provision.GroupPeer(provision.GroupOf(project.Group)),
		)
		if err != nil {
			return 0, fmt.Errorf("link the group into the Community: %w", err)
		}

		project.Linked = true

		err = l.saveProject(folder, project)
		if err != nil {
			return 0, err
		}
	}

	return provision.BotChatID(project.Group.ChannelID), nil
}

func (l *loop) saveProject(folder string, project store.Project) error {
	l.state.Projects[folder] = project

	err := l.options.SaveState(l.state)
	if err != nil {
		return fmt.Errorf("save the state: %w", err)
	}

	return nil
}

func (l *loop) handleSessionEvent(ctx context.Context, item sessionEvent) {
	live := item.live
	if live.closing {
		return
	}

	switch item.event.Kind {
	case owned.EventResult:
		l.finishTurn(ctx, live, item.event)
	case owned.EventPermission:
		l.askPermission(live, item.event.Request)
	case owned.EventQuestion:
		l.askQuestion(live, item.event)
	case owned.EventPlan:
		l.askPlan(live, item.event)
	case owned.EventCancel:
		l.cancelRequest(live, item.event.Request.ID)
	case owned.EventEnded:
		l.closeSession(live, "Session stopped.", nil)
	case owned.EventText:
		if live.turn != nil {
			live.turn.addText(item.event.Text)
		}
	case owned.EventStep:
		if live.turn != nil {
			live.turn.addStep(item.event.Step.Tool, item.event.Step.Detail)
			l.showProgress(live.turn, live.key, bot.ProgressWorking)
		}
	case owned.EventToolCall:
	}
}

func (l *loop) finishTurn(ctx context.Context, live *liveSession, result owned.Event) {
	live.busy = false
	live.changed = time.Now()

	state := bot.ProgressDone
	dropped := live.dropped
	live.dropped = 0

	switch {
	case result.Stopped:
		l.settleOpen(live, turnStoppedText)
		l.sendNotice(live.key, stoppedText+droppedText(dropped))

		state = bot.ProgressStopped
	case result.Failed:
		l.sendNotice(live.key, "Error: "+result.Text)

		state = bot.ProgressStopped
	default:
		if !live.turn.onlyCompacted() || strings.TrimSpace(result.Text) != "" {
			l.sendAnswer(ctx, live.key, live.turn, result.Text)
		}

		l.sendDroppedNote(live.key, dropped)
	}

	l.endProgress(live, state)

	if len(live.queue) > 0 {
		next := live.queue[0]
		live.queue = live.queue[1:]

		l.unmarkWaitingMessage(live.key, next.messageID)
		l.deliver(live, next.prompt)
	}

	l.openWaiting(live)
}

func (l *loop) sendAnswer(ctx context.Context, topic topicKey, answered *turn, text string) {
	l.sendMarkdown(topic, text)

	if answered != nil {
		l.speakAnswer(ctx, topic, answered.origin, text)
	}
}

func (l *loop) sendMarkdown(reply topicKey, text string) {
	l.sendMarkdownOr(reply, text, noTextNote)
}

func (l *loop) sendMarkdownOr(reply topicKey, text, emptyNote string) {
	_, err := l.sends.Send(bot.Outgoing{
		ChatID: reply.chatID, ThreadID: reply.threadID, Text: text,
		Format: bot.FormatMarkdown, Urgent: false,
		Silent: false, ReplyTo: 0,
		Rows: nil,
	})

	switch {
	case errors.Is(err, bot.ErrNoText):
		l.sendNotice(reply, emptyNote)
	case err != nil:
		l.reportf("Cannot send a message: %v", err)
	}
}

func (l *loop) showProgress(current *turn, key topicKey, state bot.ProgressState) {
	if current.progress == nil {
		current.progress = bot.NewProgress(key.chatID, key.threadID, func(messageID int64) {
			l.post(func() { l.recordProgress(key, current, messageID) })
		})
	}

	var rows [][]bot.Button
	if state == bot.ProgressWorking {
		rows = current.rows
	}

	l.sends.Update(current.progress, current.markup(state), state, rows)
}

func (l *loop) endProgress(live *liveSession, state bot.ProgressState) {
	current := live.turn
	live.turn = nil

	l.settleProgress(live.id, live.key, current, state)
}

func (l *loop) settleProgress(id string, key topicKey, current *turn, state bot.ProgressState) {
	l.clearProgress(id)

	if current == nil || current.progress == nil {
		return
	}

	l.showProgress(current, key, state)
}

func permissionOutgoing(topic topicKey, tool, summary, buttonKey string) bot.Outgoing {
	return bot.Outgoing{
		ChatID: topic.chatID, ThreadID: topic.threadID,
		Text:   "The session asks to use " + tool + ":\n" + summary,
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0,
		Rows: [][]bot.Button{{
			{Text: "Allow", Data: allowPrefix + buttonKey},
			{Text: "Refuse", Data: refusePrefix + buttonKey},
		}},
	}
}

func (l *loop) askPermission(live *liveSession, request owned.Request) {
	key, _ := l.newButtonKey()

	receipt, err := l.sends.Send(permissionOutgoing(live.key, request.Tool, request.Summary, key))
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)

		return
	}

	l.pending[key] = &pendingRequest{
		live: live, key: key, requestID: request.ID, receipt: receipt,
	}
}

func (l *loop) closeSession(live *liveSession, reason string, rows [][]bot.Button) {
	l.stopProcess(live)
	l.releaseLive(live, sessionEndedOutcome)
	l.sendDroppedNote(live.key, live.dropped)
	l.endRecorded(live.key.chatID, live.key.threadID, live.id, reason, rows)
}

func (l *loop) stopProcess(live *liveSession) {
	live.closing = true

	l.markStopped(live.session.ProcessID())

	live.session.Stop()
}

func (l *loop) releaseLive(live *liveSession, outcome string) {
	delete(l.live, live.key)

	l.dropQueue(live)

	l.closeRequests(live, outcome)
	l.endProgress(live, bot.ProgressStopped)
}

func (l *loop) sendDroppedNote(key topicKey, count int) {
	if count > 0 {
		l.sendNotice(key, strings.TrimSpace(droppedText(count)))
	}
}

func (l *loop) endRecorded(
	chatID, threadID int64, sessionID, reason string, rows [][]bot.Button,
) {
	l.setStatus(sessionID, store.StatusEnded)

	found := l.record(sessionID)
	if found != nil {
		l.sendNoticeRows(
			topicKey{chatID: chatID, threadID: threadID}, l.endNote(reason, *found), rows,
		)
	}

	l.closeTopic(chatID, threadID)
}

func (l *loop) closeRequests(live *liveSession, outcome string) {
	l.settleOpen(live, outcome)

	l.dropPickers(live.session)
}

func (l *loop) settleOpen(live *liveSession, outcome string) {
	l.settleWaiting(live, outcome, func(string) bool { return true })
}

func (l *loop) cancelRequest(live *liveSession, requestID string) {
	l.settleWaiting(live, turnStoppedText, func(id string) bool { return id == requestID })
}

type waitingRequest struct {
	id      string
	settle  func(outcome string)
	discard func()
}

func (l *loop) waitingRequests(live *liveSession) []waitingRequest {
	var waiting []waitingRequest

	for _, request := range l.pending {
		if request.live == live {
			waiting = append(waiting, waitingRequest{
				id:      request.requestID,
				settle:  func(outcome string) { l.settleRequest(request, outcome) },
				discard: func() { delete(l.pending, request.key) },
			})
		}
	}

	for _, asked := range questionsOf(l.questions, live) {
		waiting = append(waiting, waitingRequest{
			id:      asked.requestID,
			settle:  func(outcome string) { l.closeQuestion(asked, outcome, asked.index) },
			discard: func() { delete(l.questions, asked.key) },
		})
	}

	for _, asked := range plansOf(l.plans, live) {
		waiting = append(waiting, waitingRequest{
			id:      asked.requestID,
			settle:  func(outcome string) { l.settlePlan(asked, outcome) },
			discard: func() { delete(l.plans, asked.key) },
		})
	}

	return waiting
}

func (l *loop) settleWaiting(live *liveSession, outcome string, match func(requestID string) bool) {
	for _, request := range l.waitingRequests(live) {
		if match(request.id) {
			request.settle(outcome)
		}
	}
}

func settingsLine(started sessionSettings) string {
	mode, _ := started.Setting(owned.SettingMode)
	model, _ := started.Setting(owned.SettingModel)

	return "Mode: " + mode.Current + " · Model: " + model.Current
}

func (l *loop) settleRequest(request *pendingRequest, outcome string) {
	delete(l.pending, request.key)

	l.noteRequest(request.receipt, outcome)
}

func (l *loop) noteRequest(receipt *bot.Receipt, outcome string) {
	err := l.sends.Note(receipt, outcome)
	if err != nil {
		l.reportf("Cannot edit the request message: %v", err)
	}
}

func (l *loop) closeTopic(chatID, threadID int64) {
	err := l.sends.CloseTopic(chatID, threadID)
	if err != nil {
		l.reportf("Cannot close the topic: %v", err)
	}
}

func (l *loop) reopenTopic(chatID, threadID int64) {
	err := l.sends.ReopenTopic(chatID, threadID)
	if err != nil {
		l.reportf("Cannot reopen the topic: %v", err)
	}
}

func (l *loop) unlistDesks(match func(store.Session) bool) {
	for _, found := range l.state.Sessions {
		if found.Desk && match(found) {
			l.desks.unlist(found.ID)
		}
	}
}

func (l *loop) dropChat(chatID int64) {
	l.unlistDesks(func(found store.Session) bool { return found.ChatID == chatID })
	l.discardDeskRequests(func(topic topicKey) bool { return topic.chatID == chatID })

	for key, live := range maps.All(l.live) {
		if key.chatID == chatID {
			l.dropLive(live)
		}
	}

	maps.DeleteFunc(l.desks.sessions, func(_ string, desk *deskSession) bool {
		return desk.topic.chatID == chatID
	})
	maps.DeleteFunc(l.openings.topics, func(topic topicKey, _ *deskOpening) bool {
		return topic.chatID == chatID
	})

	l.forgetChat(chatID)
}

func (l *loop) dropTopic(key topicKey) {
	l.unlistDesks(func(found store.Session) bool {
		return topicKey{chatID: found.ChatID, threadID: found.ThreadID} == key
	})
	l.discardDeskRequests(func(topic topicKey) bool { return topic == key })

	maps.DeleteFunc(l.desks.sessions, func(_ string, desk *deskSession) bool {
		return desk.topic == key
	})
	delete(l.openings.topics, key)

	live := l.live[key]

	if live != nil {
		l.dropLive(live)
		l.forget(live.id)

		return
	}

	found := l.recordAt(key)
	if found != nil {
		l.forget(found.ID)
	}
}

func (l *loop) dropLive(live *liveSession) {
	l.stopProcess(live)

	delete(l.live, live.key)
	l.discardRequests(live)
}

func (l *loop) discardRequests(live *liveSession) {
	for _, request := range l.waitingRequests(live) {
		request.discard()
	}

	l.dropPickers(live.session)
}
