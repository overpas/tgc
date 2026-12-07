package reconcile

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func (l *loop) startSession(ctx context.Context, hash string) {
	mainChat := l.mainChat()

	folder, found := l.findFolder(hash)
	if !found {
		return
	}

	chatID, threadID, err := l.newTopic(ctx, folder)
	if err != nil {
		l.send(mainChat, 0, "Cannot make the topic: "+err.Error())

		return
	}

	l.nextNumber++

	started, err := owned.Start(ctx, folder)
	if err != nil {
		l.send(chatID, threadID, "Cannot start the session: "+err.Error())
		l.closeTopic(chatID, threadID)
		l.send(mainChat, 0, "Cannot start the session: "+err.Error())

		return
	}

	live := &liveSession{
		key:      topicKey{chatID: chatID, threadID: threadID},
		folder:   folder,
		session:  started,
		named:    false,
		busy:     false,
		closing:  false,
		queue:    nil,
		turn:     nil,
		number:   l.nextNumber,
		turns:    0,
		dropped:  0,
		question: nil,
		plan:     nil,
	}
	l.live[live.key] = live

	l.forwarders.Go(func() { l.forward(live) })

	l.send(
		chatID, threadID,
		"Session in "+folder+".\nWrite a message here to talk to the session.\n"+
			l.settingsLine(started),
	)
	l.send(mainChat, 0, "Session started: "+topicLink(chatID, threadID))
}

func (l *loop) findFolder(hash string) (string, bool) {
	mainChat := l.mainChat()

	folder, err := owned.FindFolder(l.options.Home, func(folder string) bool {
		return folderHash(folder) == hash
	})

	switch {
	case errors.Is(err, owned.ErrFolderGone):
		l.send(mainChat, 0, "The folder "+folder+" no longer exists.")
	case errors.Is(err, owned.ErrFolderUnknown):
		l.send(mainChat, 0, "This project is not in the recent list. Send /new again.")
	case err != nil:
		l.send(mainChat, 0, "Cannot read the recent projects: "+err.Error())
	default:
		return folder, true
	}

	return "", false
}

func (l *loop) forward(live *liveSession) {
	for event := range live.session.Events() {
		select {
		case l.inbox <- sessionEvent{live: live, event: event}:
		case <-l.quit:
		}
	}
}

func (l *loop) newTopic(ctx context.Context, folder string) (int64, int64, error) {
	chatID, err := l.groupFor(ctx, folder)
	if err != nil {
		return 0, 0, err
	}

	threadID, err := l.options.Bot.CreateTopic(ctx, chatID, newSessionTitle)

	if errors.Is(err, bot.ErrChatGone) {
		delete(l.state.Projects, folder)

		chatID, err = l.groupFor(ctx, folder)
		if err != nil {
			return 0, 0, err
		}

		threadID, err = l.options.Bot.CreateTopic(ctx, chatID, newSessionTitle)
	}

	if err != nil {
		return 0, 0, fmt.Errorf("create the topic: %w", err)
	}

	return chatID, threadID, nil
}

func (l *loop) groupFor(ctx context.Context, folder string) (int64, error) {
	project := l.state.Projects[folder]

	spec := provision.GroupSpec{
		Title:    truncate(filepath.Base(folder), groupTitleLimit),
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

func (l *loop) handleSessionEvent(item sessionEvent) {
	live := item.live
	if live.closing {
		return
	}

	switch item.event.Kind {
	case owned.EventResult:
		l.finishTurn(live, item.event)
	case owned.EventPermission:
		l.askPermission(live, item.event.Request)
	case owned.EventQuestion:
		l.askQuestion(live, item.event)
	case owned.EventPlan:
		l.askPlan(live, item.event)
	case owned.EventCancel:
		l.cancelRequest(live, item.event.Request.ID)
	case owned.EventEnded:
		l.closeSession(live, "Session stopped.")
	case owned.EventText:
		if live.turn != nil {
			live.turn.addText(item.event.Text)
		}
	case owned.EventStep:
		if live.turn != nil {
			live.turn.addStep(item.event.Step)
			l.showProgress(live.turn, live.key, bot.ProgressWorking)
		}
	}
}

func (l *loop) finishTurn(live *liveSession, result owned.Event) {
	live.busy = false

	state := bot.ProgressDone
	dropped := live.dropped
	live.dropped = 0

	switch {
	case result.Stopped:
		l.settleOpen(live, turnStoppedText)
		l.send(live.key.chatID, live.key.threadID, stoppedText+droppedText(dropped))

		state = bot.ProgressStopped
	case result.Failed:
		l.send(live.key.chatID, live.key.threadID, "Error: "+result.Text)

		state = bot.ProgressStopped
	default:
		l.sendAnswer(live, result.Text)

		if dropped > 0 {
			l.send(live.key.chatID, live.key.threadID, strings.TrimSpace(droppedText(dropped)))
		}
	}

	l.endProgress(live, state)

	if len(live.queue) > 0 {
		next := live.queue[0]
		live.queue = live.queue[1:]
		l.deliver(live, next)
	}
}

func (l *loop) sendAnswer(live *liveSession, text string) {
	_, err := l.sends.Send(bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: text,
		Markdown: true, Urgent: false, Rows: nil,
	})

	switch {
	case errors.Is(err, bot.ErrNoText):
		l.send(live.key.chatID, live.key.threadID, noTextNote)
	case err != nil:
		l.reportf("Cannot send a message: %v", err)
	}
}

func (l *loop) showProgress(current *turn, key topicKey, state bot.ProgressState) {
	if current.progress == nil {
		current.progress = bot.NewProgress(key.chatID, key.threadID)
	}

	var rows [][]bot.Button
	if state == bot.ProgressWorking {
		rows = current.rows
	}

	l.sends.UpdateWithButtons(current.progress, current.markup(state), state, rows)
}

func (l *loop) endProgress(live *liveSession, state bot.ProgressState) {
	current := live.turn
	live.turn = nil

	if current == nil || current.progress == nil {
		return
	}

	l.showProgress(current, live.key, state)
}

func (l *loop) askPermission(live *liveSession, request owned.Request) {
	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)
	text := "The session asks to use " + request.Tool + ":\n" + request.Summary

	rows := [][]bot.Button{{
		{Text: "Allow", Data: allowPrefix + key},
		{Text: "Refuse", Data: refusePrefix + key},
	}}

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: text,
		Markdown: false, Urgent: true, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)

		return
	}

	l.pending[key] = &pendingRequest{
		live: live, requestID: request.ID, receipt: receipt, text: text,
	}
}

func (l *loop) closeSession(live *liveSession, reason string) {
	live.closing = true

	live.session.Stop()
	l.finishSession(live, reason)
}

func (l *loop) finishSession(live *liveSession, reason string) {
	delete(l.live, live.key)

	l.closeRequests(live)
	l.endProgress(live, bot.ProgressStopped)
	l.send(live.key.chatID, live.key.threadID, resumeNote(reason, live))
	l.closeTopic(live.key.chatID, live.key.threadID)
}

func (l *loop) closeRequests(live *liveSession) {
	l.settleOpen(live, sessionEndedOutcome)

	for key, chosen := range l.pickers {
		if chosen.live == live {
			delete(l.pickers, key)
		}
	}
}

func (l *loop) settleOpen(live *liveSession, outcome string) {
	for key, request := range l.pending {
		if request.live != live {
			continue
		}

		delete(l.pending, key)

		l.settleRequest(request, outcome)
	}

	for _, asked := range l.questions {
		if asked.live == live {
			l.settleQuestion(asked, outcome)
		}
	}

	for _, asked := range l.plans {
		if asked.live == live {
			l.settlePlan(asked, outcome)
		}
	}
}

func (l *loop) cancelRequest(live *liveSession, requestID string) {
	for key, request := range l.pending {
		if request.live == live && request.requestID == requestID {
			delete(l.pending, key)

			l.settleRequest(request, turnStoppedText)

			return
		}
	}

	for _, asked := range l.questions {
		if asked.live == live && asked.requestID == requestID {
			l.settleQuestion(asked, turnStoppedText)

			return
		}
	}

	for _, asked := range l.plans {
		if asked.live == live && asked.requestID == requestID {
			l.settlePlan(asked, turnStoppedText)

			return
		}
	}
}

func (l *loop) settingsLine(started *owned.Session) string {
	mode, _ := started.Options(owned.SettingMode)
	model, _ := started.Options(owned.SettingModel)

	return "Mode: " + mode.Current + " · Model: " + model.Current
}

func (l *loop) settleRequest(request *pendingRequest, outcome string) {
	err := l.sends.Edit(request.receipt, request.text+"\n\n"+outcome)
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
