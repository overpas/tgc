package bot

import (
	"errors"
	"testing"
)

func TestAPIErrorMatchesSentinels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		err    error
		target error
		want   bool
	}{
		{
			name:   "chat not found",
			err:    &apiError{code: 400, description: "Bad Request: chat not found"},
			target: ErrChatGone,
			want:   true,
		},
		{
			name: "bot was kicked",
			err: &apiError{
				code: 403, description: "Forbidden: bot was kicked from the supergroup chat",
			},
			target: ErrChatGone,
			want:   true,
		},
		{
			name: "bot is not a member",
			err: &apiError{
				code: 403, description: "Forbidden: bot is not a member of the supergroup chat",
			},
			target: ErrChatGone,
			want:   true,
		},
		{
			name: "not enough rights",
			err: &apiError{
				code: 400, description: "Bad Request: not enough rights to create a topic",
			},
			target: ErrChatGone,
			want:   false,
		},
		{
			name:   "chat is not a forum",
			err:    &apiError{code: 400, description: "Bad Request: the chat is not a forum"},
			target: ErrChatGone,
			want:   false,
		},
		{
			name:   "other forbidden",
			err:    &apiError{code: 403, description: "Forbidden: bot can't initiate conversation"},
			target: ErrChatGone,
			want:   false,
		},
		{
			name:   "message thread not found",
			err:    &apiError{code: 400, description: "Bad Request: message thread not found"},
			target: ErrTopicGone,
			want:   true,
		},
		{
			name:   "topic id invalid",
			err:    &apiError{code: 400, description: "Bad Request: TOPIC_ID_INVALID"},
			target: ErrTopicGone,
			want:   true,
		},
		{
			name:   "chat not found is not a gone topic",
			err:    &apiError{code: 400, description: "Bad Request: chat not found"},
			target: ErrTopicGone,
			want:   false,
		},
		{
			name:   "unauthorized",
			err:    &apiError{code: 401, description: "Unauthorized"},
			target: ErrTokenRefused,
			want:   true,
		},
		{
			name:   "conflict",
			err:    &apiError{code: 409, description: "Conflict: terminated by other getUpdates"},
			target: ErrUpdatesTaken,
			want:   true,
		},
		{
			name:   "conflict is not a refused token",
			err:    &apiError{code: 409, description: "Conflict"},
			target: ErrTokenRefused,
			want:   false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := errors.Is(test.err, test.target); got != test.want {
				t.Fatalf("errors.Is(%v, %v) = %v, want %v", test.err, test.target, got, test.want)
			}
		})
	}
}
