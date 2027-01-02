package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/reconcile"
	"github.com/overpas/tgc/internal/session/attached"
)

const (
	deskEventBuffer  = 64
	deskOffText      = "Desk sessions are off. Run tgc setup to turn them on."
	approvalsOffText = "Desk approvals are off. Run tgc setup to turn them on."
	requestsOffText  = "Prompts and approvals from Telegram are off."
)

type deskLink struct {
	events   <-chan attached.Event
	alive    func(ctx context.Context, pid int, key string) bool
	sessions func(ctx context.Context) []attached.Event
	archived func(ctx context.Context, sessions []attached.StoppedSession) map[string]time.Time
	handOver func(ctx context.Context, key, text string, done func(attached.PromptResult)) error
	commands reconcile.DeskCommander
	allow    func(id string) error
	refuse   func(id, reason string) error
	release  func(id string) error
	answer   func(id string, answers [][]string) error
	approve  func(id string) error
	revise   func(id, text string, stop bool) error
	files    <-chan attached.FileRequest
	stop     func()
}

func (l *deskLink) connectRequests(driver *attached.Driver) {
	l.handOver = driver.Offer
	l.commands = driver
	l.allow = driver.Allow
	l.refuse = driver.Refuse
	l.release = driver.Release
	l.answer = driver.Answer
	l.approve = driver.Approve
	l.revise = driver.Revise
}

func deskOn(home string) bool {
	installed, err := attached.Installed(home)

	return err == nil && installed
}

func approvalsOn(home string) bool {
	installed, err := attached.ApprovalsInstalled(home)

	return err == nil && installed
}

func openDesk(ctx context.Context, term terminal, prepared runConfig) deskLink {
	driver := attached.New(prepared.home)
	link := deskLink{
		events: nil, alive: driver.Alive, sessions: nil, archived: driver.Archived, handOver: nil,
		allow: nil, refuse: nil, release: nil, answer: nil, approve: nil, revise: nil, files: nil,
		commands: nil,
		stop:     func() {},
	}

	if !deskOn(prepared.home) {
		_, _ = fmt.Fprintln(term.stdout, deskOffText)

		return link
	}

	server := listenHooks(ctx, term, prepared.dir.SocketPath())
	if server == nil {
		return link
	}

	events := make(chan attached.Event, deskEventBuffer)
	stopped := make(chan struct{})

	emit := forwardUntil(events, stopped)

	requested := make(chan attached.FileRequest)

	requests := openRequests(
		ctx, term, driver, prepared.dir.PromptSocketPath(), forwardUntil(requested, stopped), emit,
	)
	if requests != nil {
		link.files = requested
		link.connectRequests(driver)
	}

	if requests != nil && !approvalsOn(prepared.home) {
		_, _ = fmt.Fprintln(term.stdout, approvalsOffText)
	}

	var serving sync.WaitGroup

	serving.Go(func() { serveHooks(ctx, term, driver, server, emit) })

	link.events = events
	link.sessions = driver.Sessions
	link.stop = func() {
		close(stopped)

		_ = server.Close()

		serving.Wait()

		if requests != nil {
			_ = requests.Close()
		}
	}

	return link
}

func listenHooks(ctx context.Context, term terminal, path string) *ipc.Server {
	server, err := ipc.Listen(ctx, path)
	if errors.Is(err, ipc.ErrPathTooLong) {
		_, _ = fmt.Fprintln(
			term.stdout, "Desk sessions are off: the path of the hook socket is too long.",
		)

		return nil
	}

	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Desk sessions are off: %v\n", err)

		return nil
	}

	return server
}

func forwardUntil[T any](to chan<- T, stopped <-chan struct{}) func(T) {
	return func(value T) {
		select {
		case to <- value:
		case <-stopped:
		}
	}
}

func openRequests(
	ctx context.Context, term terminal, driver *attached.Driver, path string,
	handleFile func(attached.FileRequest), emit func(attached.Event),
) *attached.RequestServer {
	requests, err := driver.ServeRequests(ctx, path, handleFile, emit)
	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "%s Reason: %v.\n", requestsOffText, err)

		return nil
	}

	return requests
}

func serveHooks(
	ctx context.Context, term terminal, driver *attached.Driver, server *ipc.Server,
	emit func(attached.Event),
) {
	server.Serve(func(data []byte) {
		event, accepted := driver.Handle(ctx, data)
		if accepted {
			emit(event)
		}
	}, attached.Discardable, func(reason error) {
		_, _ = fmt.Fprintf(term.stderr, "Desk event dropped: %v\n", reason)
	})
}
