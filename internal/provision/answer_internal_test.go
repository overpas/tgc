//go:build !standin

package provision

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/tg"
)

type silentInvoker struct{}

func (silentInvoker) Invoke(ctx context.Context, _ bin.Encoder, _ bin.Decoder) error {
	<-ctx.Done()

	return fmt.Errorf("wait for the answer: %w", ctx.Err())
}

func TestRunEndsWithNoAnswerWhenTheConnectionNeverAnswers(t *testing.T) {
	t.Parallel()

	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			go func() {
				_, _ = io.Copy(io.Discard, conn)
				_ = conn.Close()
			}()
		}
	}()

	var plain dcs.PlainOptions

	plain.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, listener.Addr().String())
	}

	var clientOptions telegram.Options

	clientOptions.SessionStorage = new(session.StorageMemory)
	clientOptions.Resolver = dcs.Plain(plain)

	options := Options{
		APIID: 1, APIHash: "hash", Notify: func(string) {}, NoUpdates: true,
		AnswerWait: 200 * time.Millisecond, KnownSignIn: nil,
	}
	worked := false
	ended := make(chan error, 1)

	go func() {
		ended <- connect(t.Context(), options, clientOptions,
			func(context.Context, Account) error {
				worked = true

				return nil
			})
	}()

	select {
	case err = <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the connection still waits 10s after the answer wait of 200ms")
	}

	if !errors.Is(err, ErrNoAnswer) || worked ||
		err.Error() != "run the account connection: telegram does not answer in 200ms" {
		t.Fatalf("err = %v, work ran = %v, want the no-answer error and no work", err, worked)
	}
}

func TestCallEndsWithNoAnswerWhenTelegramNeverAnswersIt(t *testing.T) {
	t.Parallel()

	invoker := answerWithin(50 * time.Millisecond).Handle(silentInvoker{})

	err := invoker.Invoke(
		t.Context(), new(tg.ContactsResolveUsernameRequest), new(tg.ContactsResolvedPeer),
	)

	if !errors.Is(err, ErrNoAnswer) || err.Error() != "telegram does not answer in 50ms" {
		t.Fatalf("err = %v, want the no-answer error", err)
	}
}

func TestCallStoppedByTheCallerEndsWithTheCallerReason(t *testing.T) {
	t.Parallel()

	invoker := answerWithin(time.Minute).Handle(silentInvoker{})
	ctx, cancel := context.WithCancel(t.Context())

	cancel()

	err := invoker.Invoke(ctx, new(tg.ContactsResolveUsernameRequest), new(tg.ContactsResolvedPeer))

	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrNoAnswer) {
		t.Fatalf("err = %v, want only the cancel of the caller", err)
	}
}
