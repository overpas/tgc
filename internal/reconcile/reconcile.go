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
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	shutdownTimeout = 30 * time.Second
	inboxSize       = 64
	keyTokenLength  = 6
	sweepPeriod     = time.Minute
	listPeriod      = 5 * time.Second
	modeWait        = 2 * time.Second
)

type projectAccount interface {
	provision.GroupMaker
	Link(ctx context.Context, communityID int64, peer provision.Peer) error
	PostToTopic(ctx context.Context, group provision.Group, threadID int64, text string) (int64, error)
}

type Options struct {
	Bot             *bot.Client
	Account         projectAccount
	SaveState       func(store.State) error
	State           store.State
	Settings        store.Settings
	Home            string
	AssistantFolder string
	Out             io.Writer
	DeskEvents      <-chan attached.Event
	DeskAlive       func(ctx context.Context, pid int, key string) bool
	DeskSessions    func(ctx context.Context) []attached.Event
	DeskArchived    func(ctx context.Context, sessions []attached.StoppedSession) map[string]time.Time
	DeskHandOver    func(ctx context.Context, key, text string, done func(attached.PromptResult)) error
	DeskCommands    DeskCommander
	DeskAllow       func(id string) error
	DeskRefuse      func(id, reason string) error
	DeskRelease     func(id string) error
	DeskAnswer      func(id string, answers [][]string) error
	DeskApprove     func(id string) error
	DeskRevise      func(id, text string, stop bool) error
	FileRequests    <-chan attached.FileRequest
	OwnerMessages   <-chan string
	SettingsFiles   SettingsFiles
	SpeechEngine    speechEngine
}

type topicKey struct {
	chatID   int64
	threadID int64
}

type queuedPrompt struct {
	prompt    sessionPrompt
	messageID int64
}

type liveSession struct {
	key      topicKey
	id       string
	changed  time.Time
	session  runningSession
	prompted bool
	busy     bool
	closing  bool
	queue    []queuedPrompt
	turn     *turn
	turns    int
	dropped  int
	cleared  bool

	openAtTurnEnd func()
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

type loop struct {
	options        Options
	state          store.State
	live           map[topicKey]*liveSession
	pending        map[string]*pendingRequest
	questions      map[string]*pendingQuestion
	plans          map[string]*pendingPlan
	pickers        map[string]*picker
	lastButtonKey  int
	keyToken       string
	desks          deskTracker
	probes         probeTracker
	renamedByTgc   map[topicKey]bool
	inbox          chan sessionEvent
	calls          chan func()
	deletions      deletionTracker
	pauses         pauseTracker
	stopped        stoppedProcesses
	quit           chan struct{}
	startContinued func(ctx context.Context, folder, sessionID string, prompted bool) startedSession
	startNew       func(ctx context.Context, folder, sessionID string) startedSession
	openWindow     func(ctx context.Context, desktopApp bool, folder, conversationID string) error
	openings       openingTracker
	forwarders     sync.WaitGroup
	mediaWork      sync.WaitGroup
	files          fileTracker
	albumWait      time.Duration
	modeWait       time.Duration
	sends          *bot.SendQueue
	reporting      sync.Mutex
	sending        sync.WaitGroup
	settings       settingsState
	assistant      assistantState
	statuses       *statusTracker
	startAssistant func(
		ctx context.Context, folder, sessionID string, spec owned.AssistantSpec,
	) startedAssistant
	commandListings []*commandListing
	commandWait     time.Duration
}

func (l *loop) newButtonKey() (string, int) {
	l.lastButtonKey++

	return l.keyToken + strconv.Itoa(l.lastButtonKey), l.lastButtonKey
}

func newLoop(options Options) *loop {
	return &loop{
		options:         options,
		state:           options.State,
		live:            map[topicKey]*liveSession{},
		pending:         map[string]*pendingRequest{},
		questions:       map[string]*pendingQuestion{},
		plans:           map[string]*pendingPlan{},
		pickers:         map[string]*picker{},
		renamedByTgc:    map[topicKey]bool{},
		lastButtonKey:   0,
		keyToken:        rand.Text()[:keyTokenLength],
		desks:           newDeskTracker(),
		probes:          newProbeTracker(),
		inbox:           make(chan sessionEvent, inboxSize),
		calls:           make(chan func(), inboxSize),
		deletions:       newDeletionTracker(),
		pauses:          newPauseTracker(),
		stopped:         newStoppedProcesses(),
		quit:            make(chan struct{}),
		startContinued:  continueOwned,
		startNew:        startOwned,
		openWindow:      openDeskWindow,
		openings:        newOpeningTracker(),
		forwarders:      sync.WaitGroup{},
		mediaWork:       sync.WaitGroup{},
		files:           newFileTracker(),
		albumWait:       albumWait,
		modeWait:        modeWait,
		sends:           nil,
		reporting:       sync.Mutex{},
		sending:         sync.WaitGroup{},
		settings:        newSettingsState(options.Settings),
		assistant:       newAssistantState(),
		statuses:        newStatusTracker(),
		startAssistant:  startOwnedAssistant,
		commandListings: nil,
		commandWait:     commandWait,
	}
}

func Run(ctx context.Context, options Options) error {
	current := newLoop(options)

	current.openQueue()

	sendCtx, stopSending := context.WithCancel(context.WithoutCancel(ctx))
	defer stopSending()

	current.sending.Go(func() { current.sends.Run(sendCtx) })

	current.start(ctx)

	ticker := time.NewTicker(sweepPeriod)
	defer ticker.Stop()

	lister := time.NewTicker(listPeriod)
	defer lister.Stop()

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
		case event := <-options.DeskEvents:
			current.handleDeskEvent(ctx, event)
		case call := <-current.calls:
			call()
		case request := <-options.FileRequests:
			current.handleFileRequest(request)
		case text := <-options.OwnerMessages:
			current.sendMainPlain(text)
		case <-lister.C:
			current.listDesksAndDeleteArchived(ctx)
			current.refreshStatusLines()
			current.reloadSettings()
		case <-ticker.C:
			current.sweepDesks(ctx)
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

func (l *loop) start(ctx context.Context) {
	l.markArchivesSince()
	l.setCommands(ctx)
	l.recoverSessions(ctx)
	l.recoverDesks(ctx)
	l.probeAllPaused()
	l.listDesksAndDeleteArchived(ctx)
	l.deleteDue()
}

func (l *loop) post(call func()) {
	select {
	case l.calls <- call:
	case <-l.quit:
	}
}

func (l *loop) openQueue() {
	l.sends = bot.NewSendQueue(
		l.options.Bot,
		func(err error) { l.reportf("Cannot send a message: %v", err) },
		func(chatID, threadID int64) {
			l.post(func() { l.dropTopic(topicKey{chatID: chatID, threadID: threadID}) })
		},
		func(chatID int64) {
			l.post(func() { l.dropChat(chatID) })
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

	if assistant := l.assistant.session; assistant != nil {
		l.dropAssistantQueue()

		stopping.Go(assistant.Stop)
	}

	stopping.Wait()

	for _, live := range slices.Collect(maps.Values(l.live)) {
		l.pauseSession(live)
	}

	l.releaseDesks()

	l.files.stop()
	l.openings.cancelAll()

	close(l.quit)
	l.openings.openers.Wait()
	l.forwarders.Wait()
	l.mediaWork.Wait()

	stopWaiting := context.AfterFunc(stopCtx, stopSending)
	defer stopWaiting()

	l.sends.Close()
	l.sending.Wait()

	l.applyStatusResults()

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
		{commandSettings, "See or change the settings of tgc"},
		{commandModel, "Change the model of the assistant"},
	})
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}

	err = l.options.Bot.SetCommands(ctx, "all_group_chats", groupCommands())
	if err != nil {
		l.reportf("Cannot set the command menu: %v", err)
	}
}
