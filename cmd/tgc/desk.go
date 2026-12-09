package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/session/attached"
)

const (
	deskEventBuffer = 64
	deskOffText     = "Desk sessions are off. Run tgc setup to turn them on."
)

type deskLink struct {
	events   <-chan attached.Event
	alive    func(ctx context.Context, pid int, key string) bool
	sessions func(ctx context.Context) []attached.Event
	handOver func(key, text string, done func(attached.PromptResult)) error
	stop     func()
}

func deskOn(home string) bool {
	installed, err := attached.Installed(home)

	return err == nil && installed
}

func openDesk(ctx context.Context, term terminal, prepared runConfig) deskLink {
	driver := attached.New(prepared.home)
	link := deskLink{
		events: nil, alive: driver.Alive, sessions: nil, handOver: nil, stop: func() {},
	}

	if !deskOn(prepared.home) {
		_, _ = fmt.Fprintln(term.stdout, deskOffText)

		return link
	}

	server, err := ipc.Listen(ctx, prepared.dir.SocketPath())
	if errors.Is(err, ipc.ErrPathTooLong) {
		_, _ = fmt.Fprintln(
			term.stdout, "Desk sessions are off: the path of the hook socket is too long.",
		)

		return link
	}

	if err != nil {
		_, _ = fmt.Fprintf(term.stdout, "Desk sessions are off: %v\n", err)

		return link
	}

	events := make(chan attached.Event, deskEventBuffer)
	stopped := make(chan struct{})

	var serving sync.WaitGroup

	serving.Go(func() {
		server.Serve(func(data []byte) {
			event, accepted := driver.Handle(ctx, data)
			if !accepted {
				return
			}

			select {
			case events <- event:
			case <-stopped:
			}
		}, attached.Discardable, func(reason error) {
			_, _ = fmt.Fprintf(term.stderr, "Desk event dropped: %v\n", reason)
		})
	})

	link.events = events
	link.sessions = driver.Sessions
	link.stop = func() {
		close(stopped)

		_ = server.Close()

		serving.Wait()
	}

	return link
}
