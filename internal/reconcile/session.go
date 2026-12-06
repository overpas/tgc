package reconcile

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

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

	started, err := owned.Start(ctx, folder)
	if err != nil {
		l.send(chatID, threadID, "Cannot start the session: "+err.Error())
		l.closeTopic(ctx, chatID, threadID)
		l.send(mainChat, 0, "Cannot start the session: "+err.Error())

		return
	}

	live := &liveSession{
		key:     topicKey{chatID: chatID, threadID: threadID},
		folder:  folder,
		session: started,
		named:   false,
		busy:    false,
		closing: false,
		queue:   nil,
		turn:    nil,
	}
	l.live[live.key] = live

	l.forwarders.Go(func() { l.forward(live) })

	l.send(
		chatID, threadID,
		"Session in "+folder+".\nWrite a message here to talk to the session.",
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

func (l *loop) handleSessionEvent(ctx context.Context, item sessionEvent) {
	live := item.live
	if live.closing {
		return
	}

	switch item.event.Kind {
	case owned.EventResult:
		l.finishTurn(live, item.event)
	case owned.EventPermission:
		l.askPermission(live, item.event.Request)
	case owned.EventEnded:
		l.closeSession(ctx, live, "Session stopped.")
	case owned.EventText:
		if live.turn != nil {
			live.turn.addText(item.event.Text)
		}
	case owned.EventStep:
		if live.turn != nil {
			live.turn.addStep(item.event.Step)
			l.showProgress(live.turn, live.key, bot.ProgressWorking, false)
		}
	}
}

func (l *loop) finishTurn(live *liveSession, result owned.Event) {
	live.busy = false

	switch {
	case result.Failed:
		l.send(live.key.chatID, live.key.threadID, "Error: "+result.Text)
	case result.Text == "":
		l.send(live.key.chatID, live.key.threadID, noTextNote)
	default:
		l.sendAnswer(live, result.Text)
	}

	state := bot.ProgressDone
	if result.Failed {
		state = bot.ProgressStopped
	}

	l.endProgress(live, state)

	if len(live.queue) > 0 {
		next := live.queue[0]
		live.queue = live.queue[1:]
		l.deliver(live, next)
	}
}

func (l *loop) sendAnswer(live *liveSession, text string) {
	_, err := l.queue.Send(bot.Outgoing{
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

func (l *loop) showProgress(current *turn, key topicKey, state bot.ProgressState, final bool) {
	if current.progress == nil {
		current.progress = bot.NewProgress(key.chatID, key.threadID)
	}

	l.queue.Update(current.progress, current.markup(state), final)
}

func (l *loop) endProgress(live *liveSession, state bot.ProgressState) {
	current := live.turn
	live.turn = nil

	if current == nil || current.progress == nil {
		return
	}

	l.showProgress(current, live.key, state, true)
}

func (l *loop) askPermission(live *liveSession, request owned.Request) {
	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)
	text := "The session asks to use " + request.Tool + ":\n" + request.Summary

	rows := [][]bot.Button{{
		{Text: "Allow", Data: allowPrefix + key},
		{Text: "Refuse", Data: refusePrefix + key},
	}}

	receipt, err := l.queue.Send(bot.Outgoing{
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

func (l *loop) closeSession(ctx context.Context, live *liveSession, reason string) {
	live.closing = true

	live.session.Stop()
	l.finishSession(ctx, live, reason)
}

func (l *loop) finishSession(ctx context.Context, live *liveSession, reason string) {
	delete(l.live, live.key)

	l.endProgress(live, bot.ProgressStopped)
	l.send(live.key.chatID, live.key.threadID, resumeNote(reason, live))
	l.closeTopic(ctx, live.key.chatID, live.key.threadID)
}

func (l *loop) closeTopic(ctx context.Context, chatID, threadID int64) {
	err := l.options.Bot.CloseTopic(ctx, chatID, threadID)
	if err != nil {
		l.reportf("Cannot close the topic: %v", err)
	}
}
