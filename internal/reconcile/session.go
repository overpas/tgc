package reconcile

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func (l *loop) startSession(ctx context.Context, hash string) {
	mainChat := l.mainChat()

	folder, found := l.findFolder(ctx, hash)
	if !found {
		return
	}

	chatID, threadID, err := l.newTopic(ctx, folder)
	if err != nil {
		l.send(ctx, mainChat, 0, "Cannot make the topic: "+err.Error())

		return
	}

	started, err := owned.Start(ctx, folder)
	if err != nil {
		l.send(ctx, chatID, threadID, "Cannot start the session: "+err.Error())
		l.closeTopic(ctx, chatID, threadID)
		l.send(ctx, mainChat, 0, "Cannot start the session: "+err.Error())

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
		ctx, chatID, threadID,
		"Session in "+folder+".\nWrite a message here to talk to the session.",
	)
	l.send(ctx, mainChat, 0, "Session started: "+topicLink(chatID, threadID))
}

func (l *loop) findFolder(ctx context.Context, hash string) (string, bool) {
	mainChat := l.mainChat()

	folder, err := owned.FindFolder(l.options.Home, func(folder string) bool {
		return folderHash(folder) == hash
	})

	switch {
	case errors.Is(err, owned.ErrFolderGone):
		l.send(ctx, mainChat, 0, "The folder "+folder+" no longer exists.")
	case errors.Is(err, owned.ErrFolderUnknown):
		l.send(ctx, mainChat, 0, "This project is not in the recent list. Send /new again.")
	case err != nil:
		l.send(ctx, mainChat, 0, "Cannot read the recent projects: "+err.Error())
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
		l.finishTurn(ctx, live, item.event)
	case owned.EventPermission:
		l.askPermission(ctx, live, item.event.Request)
	case owned.EventEnded:
		l.closeSession(ctx, live, "Session stopped.")
	case owned.EventText:
		if live.turn != nil {
			live.turn.pendingText = item.event.Text
		}
	case owned.EventStep:
		l.addStep(live, item.event.Step)
	}
}

func (l *loop) finishTurn(ctx context.Context, live *liveSession, result owned.Event) {
	live.busy = false

	if result.Failed || result.Text == "" {
		text := "Error: " + result.Text
		if !result.Failed {
			text = "The session sent no text."
		}

		l.send(ctx, live.key.chatID, live.key.threadID, text)
	} else {
		_, err := l.messenger.Send(ctx, bot.Outgoing{
			ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: result.Text,
			Markdown: true, Urgent: false, Rows: nil,
		})
		if err != nil {
			l.reportf("Cannot send a message: %v", err)
		}
	}

	state := stateDone
	if result.Failed {
		state = stateStopped
	}

	l.endProgress(live, state)

	if len(live.queue) > 0 {
		next := live.queue[0]
		live.queue = live.queue[1:]
		l.deliver(ctx, live, next)
	}
}

func (l *loop) addStep(live *liveSession, step owned.Step) {
	current := live.turn
	if current == nil {
		return
	}

	if current.pendingText != "" {
		current.note = current.pendingText
		current.pendingText = ""
	}

	current.steps = append(current.steps, step)

	if current.progress == nil {
		current.progress = bot.NewProgress(live.key.chatID, live.key.threadID)
	}

	l.messenger.Update(current.progress, progressText(
		stateWorking, current.steps, current.note, time.Since(current.started),
	), false)
}

func (l *loop) endProgress(live *liveSession, state progressState) {
	current := live.turn
	live.turn = nil

	if current == nil || current.progress == nil {
		return
	}

	l.messenger.Update(current.progress, progressText(
		state, current.steps, "", time.Since(current.started),
	), true)
}

func (l *loop) askPermission(ctx context.Context, live *liveSession, request owned.Request) {
	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)
	text := "The session asks to use " + request.Tool + ":\n" + request.Summary

	rows := [][]bot.Button{{
		{Text: "Allow", Data: allowPrefix + key},
		{Text: "Refuse", Data: refusePrefix + key},
	}}

	messageID, err := l.messenger.Send(ctx, bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: text,
		Markdown: false, Urgent: true, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)

		return
	}

	l.pending[key] = &pendingRequest{
		live: live, requestID: request.ID, messageID: messageID, text: text,
	}
}

func (l *loop) closeSession(ctx context.Context, live *liveSession, reason string) {
	live.closing = true

	live.session.Stop()
	l.finishSession(ctx, live, reason)
}

func (l *loop) finishSession(ctx context.Context, live *liveSession, reason string) {
	delete(l.live, live.key)

	l.endProgress(live, stateStopped)
	l.send(ctx, live.key.chatID, live.key.threadID, resumeNote(reason, live))
	l.closeTopic(ctx, live.key.chatID, live.key.threadID)
}

func (l *loop) closeTopic(ctx context.Context, chatID, threadID int64) {
	err := l.options.Bot.CloseTopic(ctx, chatID, threadID)
	if err != nil {
		l.reportf("Cannot close the topic: %v", err)
	}
}
