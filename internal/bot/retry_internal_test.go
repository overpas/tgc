package bot

import (
	"context"
	"fmt"
	"testing"
)

func TestRetryForDoesNotResendAfterTimeoutOfACall(t *testing.T) {
	t.Parallel()

	timedOut := transportFailure(fmt.Errorf("call createForumTopic: %w", &hiddenError{
		message: "timeout", cause: context.DeadlineExceeded,
	}))

	if got := retryFor(t.Context(), timedOut, retryTransient); got != retryNone {
		t.Fatalf("retryFor(timeout, retryTransient) = %v, want retryNone", got)
	}

	if got := retryFor(t.Context(), timedOut, retryUntilFatal); got != retryBackoff {
		t.Fatalf("retryFor(timeout, retryUntilFatal) = %v, want retryBackoff", got)
	}
}

func TestRetryForResendsAfterOtherTransportFailures(t *testing.T) {
	t.Parallel()

	failed := transportFailure(errNotBotAPI)

	if got := retryFor(t.Context(), failed, retryTransient); got != retryBackoff {
		t.Fatalf("retryFor(transport, retryTransient) = %v, want retryBackoff", got)
	}
}
