package bot

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const shortTimeout = 50 * time.Millisecond

func TestRequestResendsAfterTimeoutWhenTransient(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)

		if calls.Add(1) == 1 {
			<-req.Context().Done()

			return
		}

		_, _ = res.Write([]byte(`{"ok":true,"result":{"message_id":1,"message_thread_id":2}}`))
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_, err := client.request(
		t.Context(), "editMessageText", map[string]any{}, shortTimeout, retryTransient,
	)
	if err != nil || calls.Load() != 2 {
		t.Fatalf("request() = %v after %d calls, want success after 2", err, calls.Load())
	}
}

func TestRequestDoesNotResendAfterTimeoutWhenNoDuplicate(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)

		if calls.Add(1) == 1 {
			<-req.Context().Done()

			return
		}

		_, _ = res.Write([]byte(`{"ok":true,"result":{"message_id":1,"message_thread_id":2}}`))
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_, err := client.request(
		t.Context(), "createForumTopic", map[string]any{}, shortTimeout, retryNoDuplicate,
	)
	if err == nil || calls.Load() != 1 {
		t.Fatalf("request() = %v after %d calls, want error after 1", err, calls.Load())
	}
}

func TestRetryForResendsAfterOtherTransportFailures(t *testing.T) {
	t.Parallel()

	failed := transportFailure(errNotBotAPI)

	for _, policy := range []retryPolicy{retryTransient, retryNoDuplicate} {
		if got := retryFor(failed, policy); got != retryBackoff {
			t.Fatalf("retryFor(transport, %v) = %v, want retryBackoff", policy, got)
		}
	}
}

func TestRetryForStopsOnTimeoutOnlyWhenNoDuplicate(t *testing.T) {
	t.Parallel()

	timedOut := transportFailure(fmt.Errorf("call: %w", &hiddenError{message: "t", timedOut: true}))

	if got := retryFor(timedOut, retryNoDuplicate); got != retryNone {
		t.Fatalf("retryFor(timeout, retryNoDuplicate) = %v, want retryNone", got)
	}

	if got := retryFor(timedOut, retryTransient); got != retryBackoff {
		t.Fatalf("retryFor(timeout, retryTransient) = %v, want retryBackoff", got)
	}
}
