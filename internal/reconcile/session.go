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

const (
	codeBadRequest = 400
	codeForbidden  = 403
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

	if chatIsGone(err) {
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

func chatIsGone(err error) bool {
	var apiErr *bot.APIError
	if !errors.As(err, &apiErr) {
		return false
	}

	description := strings.ToLower(apiErr.Description)

	switch apiErr.Code {
	case codeBadRequest:
		return strings.Contains(description, "chat not found")
	case codeForbidden:
		return strings.Contains(description, "bot was kicked") ||
			strings.Contains(description, "bot is not a member")
	}

	return false
}

func (l *loop) groupFor(ctx context.Context, folder string) (int64, error) {
	project, found := l.state.Projects[folder]

	if !found {
		title := truncate(filepath.Base(folder), groupTitleLimit)

		channelID, err := l.options.Account.CreateGroup(ctx, title, folder, true)
		if err != nil {
			return 0, fmt.Errorf("create the group: %w", err)
		}

		project = store.Project{BotChatID: provision.BotChatID(channelID), BotAdded: false, Linked: false}

		err = l.saveProject(folder, project)
		if err != nil {
			return 0, err
		}
	}

	channelID := provision.ChannelID(project.BotChatID)

	if !project.BotAdded {
		err := l.options.Account.AddBot(ctx, channelID, l.options.BotUserName, true)
		if err != nil {
			return 0, fmt.Errorf("add the bot to the group: %w", err)
		}

		project.BotAdded = true

		err = l.saveProject(folder, project)
		if err != nil {
			return 0, err
		}
	}

	if !project.Linked {
		peer := provision.Peer{Kind: provision.PeerGroup, ID: channelID, UserName: ""}

		err := l.options.Account.Link(ctx, l.state.CommunityChannelID, peer)
		if err != nil {
			return 0, fmt.Errorf("link the group into the Community: %w", err)
		}

		project.Linked = true

		err = l.saveProject(folder, project)
		if err != nil {
			return 0, err
		}
	}

	return project.BotChatID, nil
}

func (l *loop) saveProject(folder string, project store.Project) error {
	l.state.Projects[folder] = project

	err := l.options.Dir.SaveState(l.state)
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
		live.busy = false

		text := item.event.Text
		if item.event.Failed {
			text = "Error: " + text
		}

		if text == "" {
			text = "The session sent no text."
		}

		l.send(ctx, live.key.chatID, live.key.threadID, text)

		if len(live.queue) > 0 {
			next := live.queue[0]
			live.queue = live.queue[1:]
			l.deliver(ctx, live, next)
		}
	case owned.EventPermission:
		l.askPermission(ctx, live, item.event.Request)
	case owned.EventEnded:
		l.closeSession(ctx, live, "Session stopped.")
	}
}

func (l *loop) askPermission(ctx context.Context, live *liveSession, request owned.Request) {
	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)
	text := "The session asks to use " + request.Tool + ":\n" + request.Summary

	rows := [][]bot.Button{{
		{Text: "Allow", Data: allowPrefix + key},
		{Text: "Refuse", Data: refusePrefix + key},
	}}

	messageID, err := l.options.Bot.Send(ctx, live.key.chatID, live.key.threadID, text, rows)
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
	delete(l.live, live.key)

	l.send(ctx, live.key.chatID, live.key.threadID, resumeNote(reason, live))
	l.closeTopic(ctx, live.key.chatID, live.key.threadID)
}

func (l *loop) closeTopic(ctx context.Context, chatID, threadID int64) {
	err := l.options.Bot.CloseTopic(ctx, chatID, threadID)
	if err != nil {
		l.reportf("Cannot close the topic: %v", err)
	}
}
