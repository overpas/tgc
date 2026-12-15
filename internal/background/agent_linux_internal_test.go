//go:build linux

package background

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/overpas/tgc/internal/background/systemd"
)

func TestReadGivesTheAgentOfTheUnitFileWithoutTheMarker(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)

	home := t.TempDir()
	text := systemd.Render(systemd.Service{
		Program:     "/opt/tgc/tgc",
		Environment: map[string]string{"PATH": "/usr/bin", markerName: "1"},
		LogPath:     LogPath(home),
		RestartWait: throttleWait,
		StopWait:    stopWaitSecs,
	})

	mkdirErr := os.MkdirAll(filepath.Join(config, "systemd", "user"), 0o700)
	writeErr := os.WriteFile(unitPath(home), text, 0o600)

	got, found, readErr := Read(home)

	if mkdirErr != nil || writeErr != nil || readErr != nil || !found {
		t.Fatalf("Read() = %+v, %v, %v, %v, %v", got, found, mkdirErr, writeErr, readErr)
	}

	if got.Program != "/opt/tgc/tgc" ||
		!maps.Equal(got.Environment, map[string]string{"PATH": "/usr/bin"}) {
		t.Fatalf("Read() = %+v, want the program and the environment without the marker", got)
	}
}

func TestReadNeedsNoUnitFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	_, found, err := Read(t.TempDir())

	if err != nil || found {
		t.Fatalf("Read() = %v, %v, want no file and no error", found, err)
	}
}

func TestLogPathFollowsTheStateFolderOfTheOwner(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/var/me/state")

	if got := LogPath("/home/me"); got != "/var/me/state/tgc/tgc.log" {
		t.Fatalf("LogPath() = %s", got)
	}
}
