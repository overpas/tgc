package main

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	hookReadWait  = time.Second
	hookSendWait  = 500 * time.Millisecond
	envelopeSlack = 256
)

func hook(ctx context.Context, term terminal) {
	dir, err := store.Open()
	if err != nil {
		return
	}

	limit := ipc.MaxEvent - envelopeSlack
	read := make(chan []byte, 1)

	go func() {
		data, _ := io.ReadAll(io.LimitReader(term.stdin, int64(limit)+1))

		read <- data
	}()

	var data []byte

	select {
	case data = <-read:
	case <-time.After(hookReadWait):
		return
	}

	if len(data) == 0 || len(data) > limit {
		return
	}

	wrapped, err := attached.Wrap(os.Getppid(), data)
	if err != nil {
		return
	}

	_ = ipc.Send(ctx, dir.SocketPath(), wrapped, hookSendWait)
}
