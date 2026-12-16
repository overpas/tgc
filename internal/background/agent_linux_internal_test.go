//go:build linux

package background

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/overpas/tgc/internal/background/systemd"
)

func TestReadGivesTheAgentOfTheUnitFileWithoutTheMarker(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	text := systemd.Render(systemd.Service{
		Command: systemd.Command{
			Program:     "/opt/tgc/tgc",
			Environment: map[string]string{"PATH": "/usr/bin", markerName: "1"},
		},
		LogPath:     LogPath(home),
		RestartWait: throttleWait,
		StopWait:    stopWaitSecs,
	})

	path := filepath.Join(t.TempDir(), unitName)
	writeErr := os.WriteFile(path, text, 0o600)

	got, found, readErr := readUnit(path)

	if writeErr != nil || readErr != nil || !found {
		t.Fatalf("readUnit() = %+v, %v, %v, %v", got, found, writeErr, readErr)
	}

	if got.Program != "/opt/tgc/tgc" ||
		!maps.Equal(got.Environment, map[string]string{"PATH": "/usr/bin"}) {
		t.Fatalf("readUnit() = %+v, want the program and the environment without the marker", got)
	}
}

func TestReadUnitNeedsNoUnitFile(t *testing.T) {
	t.Parallel()

	_, found, err := readUnit(filepath.Join(t.TempDir(), unitName))

	if err != nil || found {
		t.Fatalf("readUnit() = %v, %v, want no file and no error", found, err)
	}
}

func TestChooseFolderFollowsTheFolderThatTheManagerReads(t *testing.T) {
	t.Parallel()

	home := "/home/owner"
	preferred := "/tmp/config/systemd/user"
	other := "/home/owner/.config/systemd/user"

	cases := []struct {
		name      string
		answer    result
		answerErr error
		want      string
		wantErr   error
	}{
		{
			"the manager lists the preferred folder",
			result{output: "UnitPath=/etc/systemd/user " + preferred + "\n", code: 0},
			nil, preferred, nil,
		},
		{
			"the manager lists another folder",
			result{output: "UnitPath=/etc/systemd/user " + other + "\n", code: 0},
			nil, other, nil,
		},
		{
			"the manager lists no folder of the owner",
			result{output: "UnitPath=/etc/systemd/user\n", code: 0},
			nil, preferred, errUnitFolder,
		},
		{
			"the manager answers with an error",
			result{output: "no bus", code: 1},
			nil, preferred, errSystemctl,
		},
		{"systemctl does not run", result{output: "", code: 0}, errSystemctl, preferred, errSystemctl},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := chooseFolder(testCase.answer, testCase.answerErr, home, preferred)

			if got.path != testCase.want || !errors.Is(got.unread, testCase.wantErr) {
				t.Fatalf("chooseFolder() = %+v, want %q, error %v", got, testCase.want, testCase.wantErr)
			}
		})
	}
}
