package owned

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

const watchedID = "abc"

func TestOpenElsewhereNeedsMatchingIDAndLiveProcess(t *testing.T) {
	t.Parallel()

	dead := exec.CommandContext(t.Context(), "true")

	err := dead.Run()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		sessionID string
		pid       int
		want      bool
	}{
		{name: "live process and same id", sessionID: watchedID, pid: os.Getpid(), want: true},
		{name: "dead process", sessionID: watchedID, pid: dead.Process.Pid, want: false},
		{name: "another session id", sessionID: "other", pid: os.Getpid(), want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			err := os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o700)
			if err != nil {
				t.Fatal(err)
			}

			record, err := json.Marshal(map[string]any{"sessionId": test.sessionID, "pid": test.pid})
			if err != nil {
				t.Fatal(err)
			}

			err = os.WriteFile(filepath.Join(home, ".claude", "sessions", "1.json"), record, 0o600)
			if err != nil {
				t.Fatal(err)
			}

			got := OpenElsewhere(home, watchedID)

			if got != test.want {
				t.Fatalf("OpenElsewhere() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestStopLeftoverStopsAProcessThatNamesTheSession(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "sh", "-c", "sleep 30; true", "session-one")
	cmd.SysProcAttr = new(syscall.SysProcAttr)
	cmd.SysProcAttr.Setpgid = true

	err := cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()

		close(exited)
	}()

	StopLeftover(t.Context(), cmd.Process.Pid, "session-one")

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)

		t.Fatal("process still runs, want it stopped")
	}
}

func TestStopLeftoverKeepsAProcessThatNamesAnotherSession(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "sh", "-c", "sleep 30; true", "session-two")
	cmd.SysProcAttr = new(syscall.SysProcAttr)
	cmd.SysProcAttr.Setpgid = true

	err := cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()

		close(exited)
	}()

	StopLeftover(t.Context(), cmd.Process.Pid, "session-one")

	select {
	case <-exited:
		t.Fatal("process ended, want it to run")
	case <-time.After(time.Second):
	}

	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)

	<-exited
}

func TestIdentityArgsUseTheResumeFlagInsteadOfASessionID(t *testing.T) {
	t.Parallel()

	resumed := identityArgs(true, "abc")
	started := identityArgs(false, "abc")

	if !slices.Equal(resumed, []string{"--resume", "abc"}) ||
		!slices.Equal(started, []string{"--session-id", "abc"}) {
		t.Fatalf("identityArgs() = %q and %q", resumed, started)
	}
}
