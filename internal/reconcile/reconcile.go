package reconcile

import (
	"context"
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
	shutdownTimeout = 30 * time.Second
	inboxSize       = 64
)

type projectAccount interface {
	provision.GroupMaker
	Link(ctx context.Context, communityID int64, peer provision.Peer) error
}

type Options struct {
	Bot       *bot.Client
	Account   projectAccount
	SaveState func(store.State) error
	State     store.State
	Settings  store.Settings
	Home      string
	Out       io.Writer
}

type topicKey struct {
	chatID   int64
	threadID int64
}

type liveSession struct {
	key      topicKey
	folder   string
	session  *owned.Session
	named    bool
	busy     bool
	closing  bool
	queue    []string
	turn     *turn
	number   int
	turns    int
	dropped  int
	question *pendingQuestion
	plan     *pendingPlan
}

type pendingRequest struct {
	live      *liveSession
	requestID string
	receipt   *bot.Receipt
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
	questions   map[string]*pendingQuestion
	plans       map[string]*pendingPlan
	pickers     map[string]*picker
	nextRequest int
	nextNumber  int
	inbox       chan sessionEvent
	quit        chan struct{}
	forwarders  sync.WaitGroup
	sends       *bot.SendQueue
	reporting   sync.Mutex
	sending     sync.WaitGroup
}

func Run(ctx context.Context, options Options) error {
	current := &loop{
		options:     options,
		state:       options.State,
		live:        map[topicKey]*liveSession{},
		pending:     map[string]*pendingRequest{},
		questions:   map[string]*pendingQuestion{},
		plans:       map[string]*pendingPlan{},
		pickers:     map[string]*picker{},
		nextRequest: 0,
		nextNumber:  0,
		inbox:       make(chan sessionEvent, inboxSize),
		quit:        make(chan struct{}),
		forwarders:  sync.WaitGroup{},
		sends:       nil,
		reporting:   sync.Mutex{},
		sending:     sync.WaitGroup{},
	}

	current.sends = bot.NewSendQueue(options.Bot, func(err error) {
		current.reportf("Cannot send a message: %v", err)
	})

	sendCtx, stopSending := context.WithCancel(context.WithoutCancel(ctx))
	defer stopSending()

	current.sending.Go(func() { current.sends.Run(sendCtx) })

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
			current.handleSessionEvent(event)
		case err := <-fatal:
			current.shutdown(ctx, stopSending)
			pollers.Wait()

			return err
		case <-ctx.Done():
			current.shutdown(ctx, stopSending)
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

			fatal <- err

			return
		}

		select {
		case updates <- batch:
		case <-ctx.Done():
			return
		}
	}
}

func (l *loop) shutdown(ctx context.Context, stopSending context.CancelFunc) {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	var stopping sync.WaitGroup

	for _, live := range l.live {
		live.closing = true

		stopping.Go(live.session.Stop)
	}

	stopping.Wait()

	for _, live := range l.live {
		l.finishSession(live, "Session ended.")
	}

	close(l.quit)
	l.forwarders.Wait()

	stopWaiting := context.AfterFunc(stopCtx, stopSending)
	defer stopWaiting()

	l.sends.Close()
	l.sending.Wait()
}

func (l *loop) reportf(format string, args ...any) {
	l.reporting.Lock()
	defer l.reporting.Unlock()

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
		{commandStop, "Stop the running turn"},
		{commandMode, "Change the mode of this session"},
		{commandModel, "Change the model of this session"},
		{commandEffort, "Change the effort of this session"},
		{commandClose, "End the session of this topic"},
	})
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}
}
