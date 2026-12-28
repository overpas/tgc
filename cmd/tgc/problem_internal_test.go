package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

func TestOwnerProblemNamesTheReasonAndTheFixOfEachOwnerProblem(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "no setup",
			err:  fmt.Errorf("start: %w", errNotSetUp),
			want: "tgc stopped: tgc is not set up. Run tgc setup first.",
		},
		{
			name: "sign-in ended by Telegram",
			err:  fmt.Errorf("run the account connection: %w", provision.ErrSignInEnded),
			want: "tgc stopped: Telegram ended the sign-in of tgc. Run tgc setup again.",
		},
		{
			name: "bot token refused",
			err:  fmt.Errorf("run the loop: %w", bot.ErrTokenRefused),
			want: "tgc stopped: Telegram refuses the bot token. Run tgc setup again.",
		},
		{
			name: "updates taken",
			err:  fmt.Errorf("run the loop: %w", bot.ErrUpdatesTaken),
			want: "tgc stopped: another program reads the updates of the bot. " +
				"Stop that program, then run tgc start.",
		},
		{
			name: "bad setting",
			err:  fmt.Errorf("read the settings: %w", store.SettingError{Detail: "folders is bad"}),
			want: "tgc stopped: the settings file has a bad value: folders is bad. " +
				"Fix the settings file, then run tgc start.",
		},
		{
			name: "locked secret store",
			err:  fmt.Errorf("read the stored secrets: %w", secret.ErrStillLocked),
			want: "tgc stopped: the secret store is locked. Unlock it, then run tgc start.",
		},
		{
			name: "refused read of the secrets",
			err:  fmt.Errorf("read the stored secrets: %w", secret.ErrRefused),
			want: "tgc stopped: the read of the stored secrets was refused. " +
				"Run tgc start, and on macOS click Always Allow.",
		},
		{
			name: "no app id",
			err:  errNoAPIID,
			want: "tgc stopped: the app id and hash are missing. " +
				"Run tgc setup again in a terminal where TGC_API_ID and TGC_API_HASH are set.",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, isProblem := ownerProblem(testCase.err)

			if !isProblem || got.text() != testCase.want {
				t.Fatalf("ownerProblem() = %q, %v, want %q", got.text(), isProblem, testCase.want)
			}
		})
	}
}

func TestOwnerProblemMarksOnlyTheFailedReadsOfTheSecrets(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "a refused read", err: fmt.Errorf("read: %w", secret.ErrRefused), want: true},
		{name: "a locked store", err: fmt.Errorf("read: %w", secret.ErrStillLocked), want: true},
		{name: "another problem", err: errNotSetUp, want: false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, _ := ownerProblem(testCase.err)

			if got.secretsUnread != testCase.want {
				t.Fatalf("ownerProblem() secretsUnread = %v, want %v", got.secretsUnread, testCase.want)
			}
		})
	}
}

var errReset = errors.New("the connection was reset")

func TestOwnerProblemLeavesOtherErrorsAlone(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		errReset,
		fmt.Errorf("run the loop: %w", errReset),
		errRunning,
	} {
		got, isProblem := ownerProblem(err)

		if isProblem {
			t.Fatalf("ownerProblem(%v) = %q, want an error that is not a problem", err, got.text())
		}
	}
}

func TestBackgroundProblemStopsTgcWhenAnotherTgcRuns(t *testing.T) {
	t.Parallel()

	got, isProblem := backgroundProblem(fmt.Errorf("start: %w", errRunning))

	want := "tgc stopped: another tgc already runs. Stop it, then run tgc start."

	if !isProblem || got.text() != want {
		t.Fatalf("backgroundProblem() = %q, %v, want %q", got.text(), isProblem, want)
	}

	_, other := backgroundProblem(errReset)
	_, owner := backgroundProblem(errNotSetUp)

	if other || !owner {
		t.Fatalf("backgroundProblem() = %v, %v, want owner problems kept only", other, owner)
	}
}
