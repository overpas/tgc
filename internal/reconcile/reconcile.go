package reconcile

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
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
	keyTokenLength  = 6
	deleteCheck     = time.Minute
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
	key     topicKey
	id      string
	folder  string
	changed time.Time
	session *owned.Session
	named   bool
	busy    bool
	closing bool
	queue   []string
	turn    *turn
	turns   int
	dropped int
}

type pendingRequest struct {
	live      *liveSession
	key       string
	requestID string
	receipt   *bot.Receipt
}

type sessionEvent struct {
	live  *liveSession
	event owned.Event
}

type progressSent struct {
	key       topicKey
	turn      *turn
	messageID int64
}

type deletion struct {
	id  string
	err error
}

type loop struct {
	options       Options
	state         store.State
	live          map[topicKey]*liveSession
	pending       map[string]*pendingRequest
	questions     map[string]*pendingQuestion
	plans         map[string]*pendingPlan
	pickers       map[string]*picker
	lastButtonKey int
	keyToken      string
	inbox         chan sessionEvent
	progressIDs   chan progressSent
	deletions     chan deletion
	goneTopics    chan topicKey
	deleting      map[string]bool
	deleteRetry   map[string]time.Time
	unconfirmed   []pendingPause
	probes        chan probe
	probing       map[string]bool
	probeNext     int
	quit          chan struct{}
	forwarders    sync.WaitGroup
	sends         *bot.SendQueue
	reporting     sync.Mutex
	sending       sync.WaitGroup
}

func (l *loop) newButtonKey() (string, int) {
	l.lastButtonKey++

	return l.keyToken + strconv.Itoa(l.lastButtonKey), l.lastButtonKey
}

func newLoop(options Options) *loop {
	return &loop{
		options:       options,
		state:         options.State,
		live:          map[topicKey]*liveSession{},
		pending:       map[string]*pendingRequest{},
		questions:     map[string]*pendingQuestion{},
		plans:         map[string]*pendingPlan{},
		pickers:       map[string]*picker{},
		lastButtonKey: 0,
		keyToken:      rand.Text()[:keyTokenLength],
		inbox:         make(chan sessionEvent, inboxSize),
		progressIDs:   make(chan progressSent, inboxSize),
		deletions:     make(chan deletion, inboxSize),
		goneTopics:    make(chan topicKey, inboxSize),
		deleting:      map[string]bool{},
		deleteRetry:   map[string]time.Time{},
		unconfirmed:   nil,
		probes:        make(chan probe, inboxSize),
		probing:       map[string]bool{},
		probeNext:     0,
		quit:          make(chan struct{}),
		forwarders:    sync.WaitGroup{},
		sends:         nil,
		reporting:     sync.Mutex{},
		sending:       sync.WaitGroup{},
	}
}

func Run(ctx context.Context, options Options) error {
	current := newLoop(options)

	current.openQueue()

	sendCtx, stopSending := context.WithCancel(context.WithoutCancel(ctx))
	defer stopSending()

	current.sending.Go(func() { current.sends.Run(sendCtx) })

	current.setCommands(ctx)
	current.recoverSessions(ctx)
	current.probeAllPaused()
	current.deleteDue()

	ticker := time.NewTicker(deleteCheck)
	defer ticker.Stop()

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
		case sent := <-current.progressIDs:
			current.recordProgress(sent)
		case done := <-current.deletions:
			current.finishDeletion(done)
		case result := <-current.probes:
			current.finishProbe(result)
		case key := <-current.goneTopics:
			current.dropTopic(key)
		case <-ticker.C:
			current.deleteDue()
			current.probeNextPaused()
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

func (l *loop) openQueue() {
	l.sends = bot.NewSendQueue(
		l.options.Bot,
		func(err error) { l.reportf("Cannot send a message: %v", err) },
		func(chatID, threadID int64) {
			select {
			case l.goneTopics <- topicKey{chatID: chatID, threadID: threadID}:
			case <-l.quit:
			}
		},
	)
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

	for _, live := range slices.Collect(maps.Values(l.live)) {
		l.pauseSession(live)
	}

	close(l.quit)
	l.forwarders.Wait()

	stopWaiting := context.AfterFunc(stopCtx, stopSending)
	defer stopWaiting()

	l.sends.Close()
	l.sending.Wait()

	l.confirmPauses()
}

func (l *loop) reportf(format string, args ...any) {
	l.reporting.Lock()
	defer l.reporting.Unlock()

	_, _ = fmt.Fprintf(l.options.Out, format+"\n", args...)
}

func (l *loop) setCommands(ctx context.Context) {
	err := l.options.Bot.SetCommands(ctx, "all_private_chats", [][2]string{
		{commandNew, "Start a session in a recent project"},
		{commandList, "List the sessions with their state"},
	})
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}

	err = l.options.Bot.SetCommands(ctx, "all_group_chats", groupCommands())
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}
}
