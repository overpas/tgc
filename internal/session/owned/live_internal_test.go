package owned

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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
