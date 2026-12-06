package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	pollRetryWait    = 5 * time.Second
	shutdownTimeout  = 30 * time.Second
	inboxSize        = 64
	codeUnauthorized = 401
	codeConflict     = 409
)

var (
	errTokenRefused = errors.New(
		"telegram refuses the bot token. Check the bot in BotFather, then run tgc setup again",
	)
	errTokenShared = errors.New(
		"another program reads the updates of this bot. Stop it, then run tgc again",
	)
)

type Options struct {
	Bot         *bot.Client
	Account     provision.Account
	Dir         store.Dir
	State       store.State
	Settings    store.Settings
	BotUserName string
	Home        string
	Out         io.Writer
}

type topicKey struct {
	chatID   int64
	threadID int64
}

type liveSession struct {
	key     topicKey
	folder  string
	session *owned.Session
	named   bool
	busy    bool
	closing bool
	queue   []string
}

type pendingRequest struct {
	live      *liveSession
	requestID string
	messageID int64
	text      string
}

type sessionEvent struct {
	live  *liveSession
	event owned.Event
}

type loop struct {
	options     Options
	state       store.State
	live        map[topicKey]*liveSession
	pending     map[string]*pendingRequest
	nextRequest int
	inbox       chan sessionEvent
	quit        chan struct{}
	forwarders  sync.WaitGroup
}

func Run(ctx context.Context, options Options) error {
	current := &loop{
		options:     options,
		state:       options.State,
		live:        map[topicKey]*liveSession{},
		pending:     map[string]*pendingRequest{},
		nextRequest: 0,
		inbox:       make(chan sessionEvent, inboxSize),
		quit:        make(chan struct{}),
		forwarders:  sync.WaitGroup{},
	}

	current.setCommands(ctx)

	updates := make(chan []bot.Update)
	fatal := make(chan error, 1)

	var pollers sync.WaitGroup

	pollers.Go(func() { current.poll(ctx, updates, fatal) })

	for {
		select {
		case batch := <-updates:
			for _, update := range batch {
				current.handleUpdate(ctx, update)
			}
		case event := <-current.inbox:
			current.handleSessionEvent(ctx, event)
		case err := <-fatal:
			current.shutdown(ctx)
			pollers.Wait()

			return err
		case <-ctx.Done():
			current.shutdown(ctx)
			pollers.Wait()

			return nil
		}
	}
}

func (l *loop) poll(ctx context.Context, updates chan<- []bot.Update, fatal chan<- error) {
	for ctx.Err() == nil {
		batch, err := l.options.Bot.Poll(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}

			var apiErr *bot.APIError
			if errors.As(err, &apiErr) && apiErr.Code == codeUnauthorized {
				fatal <- errTokenRefused

				return
			}

			if errors.As(err, &apiErr) && apiErr.Code == codeConflict {
				fatal <- errTokenShared

				return
			}

			l.reportf("Telegram cannot be reached: %v. tgc tries again.", err)

			select {
			case <-time.After(pollRetryWait):
			case <-ctx.Done():
				return
			}

			continue
		}

		select {
		case updates <- batch:
		case <-ctx.Done():
			return
		}
	}
}

func (l *loop) shutdown(ctx context.Context) {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	for _, live := range l.live {
		l.closeSession(stopCtx, live, "Session ended.")
	}

	close(l.quit)
	l.forwarders.Wait()
}

func (l *loop) reportf(format string, args ...any) {
	_, _ = fmt.Fprintf(l.options.Out, format+"\n", args...)
}

func (l *loop) setCommands(ctx context.Context) {
	err := l.options.Bot.SetCommands(ctx, "all_private_chats", [][2]string{
		{"new", "Start a session in a recent project"},
	})
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}

	err = l.options.Bot.SetCommands(ctx, "all_group_chats", [][2]string{
		{commandClose, "End the session of this topic"},
	})
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}
}
