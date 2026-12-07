package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSaveStateKeepsOldFileWhenWriteFails(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := at(path)
	if err != nil {
		t.Fatal(err)
	}

	var first State

	first.OwnerID = 7
	first.Projects = map[string]Project{
		"/a": {Group: Group{ChannelID: 1, AccessHash: 0, BotAdded: false}, Linked: false},
	}

	err = dir.SaveState(first)
	if err != nil {
		t.Fatal(err)
	}

	readOnly := fs.FileMode(0o5) << 6

	err = os.Chmod(path, readOnly)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(path, readOnly|fs.FileMode(0o2)<<6) })

	var second State

	second.OwnerID = 8

	saveErr := dir.SaveState(second)
	if saveErr == nil {
		t.Fatal("SaveState succeeded in a read-only folder")
	}

	got, found, err := dir.LoadState()
	if err != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, err)
	}

	if got.OwnerID != 7 || got.Projects["/a"].Group.ChannelID != 1 {
		t.Fatalf("state = %+v, want the first state", got)
	}
}

func TestLoadStateRoundTrip(t *testing.T) {
	t.Parallel()

	dir, err := at(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	_, found, err := dir.LoadState()
	if err != nil || found {
		t.Fatalf("empty LoadState() = %v, %v", found, err)
	}

	want := State{
		Version: 0, OwnerID: 7, BotUserName: "b_bot", CommunityChannelID: 4,
		Group: Group{ChannelID: 5, AccessHash: 6, BotAdded: true}, MainLinked: true,
		Projects: map[string]Project{
			"/p": {Group: Group{ChannelID: 9, AccessHash: 0, BotAdded: true}, Linked: false},
		},
		Sessions: nil,
	}

	err = dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, found, err := dir.LoadState()
	if err != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, err)
	}

	want.Version = got.Version
	if got.OwnerID != want.OwnerID || got.BotUserName != want.BotUserName ||
		got.CommunityChannelID != want.CommunityChannelID ||
		got.Group != want.Group || !got.MainLinked ||
		got.Projects["/p"] != want.Projects["/p"] {
		t.Fatalf("state = %+v, want %+v", got, want)
	}
}

func TestLoadStateRefusesUnknownVersion(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := at(path)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(path, "state.json"), []byte(`{"version":99}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _, loadErr := dir.LoadState()

	if !errors.Is(loadErr, errUnknownVersion) {
		t.Fatalf("LoadState() error = %v, want ErrUnknownVersion", loadErr)
	}
}

func TestLoadSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content *string
		want    int
		wantErr bool
	}{
		{name: "missing file gives the default", content: nil, want: 10, wantErr: false},
		{name: "value 25", content: new("folders: 25\n"), want: 25, wantErr: false},
		{name: "value 0", content: new("folders: 0\n"), want: 0, wantErr: true},
		{name: "value 101", content: new("folders: 101\n"), want: 0, wantErr: true},
		{name: "value abc", content: new("folders: abc\n"), want: 0, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := t.TempDir()

			dir, err := at(path)
			if err != nil {
				t.Fatal(err)
			}

			if test.content != nil {
				err = os.WriteFile(filepath.Join(path, "settings"), []byte(*test.content), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			got, loadErr := dir.LoadSettings()

			if test.wantErr {
				if !errors.Is(loadErr, errSetting) || !strings.Contains(loadErr.Error(), "folders") {
					t.Fatalf("LoadSettings() error = %v, want a message that names folders", loadErr)
				}

				return
			}

			if loadErr != nil || got.Folders != test.want {
				t.Fatalf("LoadSettings() = %d, %v, want %d", got.Folders, loadErr, test.want)
			}
		})
	}
}

func TestEnsureSettingsWritesDefaultOnce(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := at(path)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(path, "settings"), []byte("folders: 3\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = dir.EnsureSettings()
	if err != nil {
		t.Fatal(err)
	}

	got, err := dir.LoadSettings()
	if err != nil || got.Folders != 3 {
		t.Fatalf("LoadSettings() = %d, %v, want 3", got.Folders, err)
	}
}

func TestLockRefusesSecondHolder(t *testing.T) {
	t.Parallel()

	dir, err := at(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	first, err := dir.Lock()
	if err != nil {
		t.Fatal(err)
	}

	_, secondErr := dir.Lock()

	if !errors.Is(secondErr, ErrLocked) {
		t.Fatalf("second Lock() error = %v, want ErrLocked", secondErr)
	}

	err = first.Release()
	if err != nil {
		t.Fatal(err)
	}

	third, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() after release: %v", err)
	}

	_ = third.Release()
}

func TestLoadSettingsKeepDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content *string
		want    int
		wantErr bool
	}{
		{name: "no line gives 14 days", content: new("folders: 5\n"), want: 14, wantErr: false},
		{name: "value 30", content: new("keep days: 30\n"), want: 30, wantErr: false},
		{name: "never gives no deletion", content: new("keep days: never\n"), want: 0, wantErr: false},
		{name: "value 0", content: new("keep days: 0\n"), want: 0, wantErr: true},
		{name: "value 366", content: new("keep days: 366\n"), want: 0, wantErr: true},
		{name: "value x", content: new("keep days: x\n"), want: 0, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := t.TempDir()

			dir, err := at(path)
			if err != nil {
				t.Fatal(err)
			}

			err = os.WriteFile(filepath.Join(path, "settings"), []byte(*test.content), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			got, loadErr := dir.LoadSettings()

			if test.wantErr {
				if !errors.Is(loadErr, errSetting) || !strings.Contains(loadErr.Error(), "keep days") {
					t.Fatalf("LoadSettings() error = %v, want a message that names keep days", loadErr)
				}

				return
			}

			if loadErr != nil || got.KeepDays != test.want {
				t.Fatalf("LoadSettings() = %d, %v, want %d", got.KeepDays, loadErr, test.want)
			}
		})
	}
}

func TestLoadStateReadsVersionOneWithoutSessions(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := at(path)
	if err != nil {
		t.Fatal(err)
	}

	old := `{"version":1,"ownerId":7,"projects":{"/p":{"group":{"channelId":9},"linked":true}}}`

	err = os.WriteFile(filepath.Join(path, "state.json"), []byte(old), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	got, found, loadErr := dir.LoadState()

	if loadErr != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, loadErr)
	}

	if got.OwnerID != 7 || got.Projects["/p"].Group.ChannelID != 9 || len(got.Sessions) != 0 {
		t.Fatalf("state = %+v, want the project and no sessions", got)
	}
}

func TestLoadStateKeepsSessions(t *testing.T) {
	t.Parallel()

	dir, err := at(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{
		{
			ID: "a", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Fix it",
			Status: StatusOpen, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
			EndedAt: time.Time{}, ProcessID: 42, ProgressMessageID: 17, Prompted: true,
		},
		{
			ID: "b", Folder: "/p", ChatID: -100, ThreadID: 4, TopicName: "Old",
			Status: StatusEnded, StartedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
			EndedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), ProcessID: 0,
			ProgressMessageID: 0, Prompted: false,
		},
	}

	err = dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !slices.Equal(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateRefusesVersionThree(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := at(path)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(path, "state.json"), []byte(`{"version":3}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _, loadErr := dir.LoadState()

	if !errors.Is(loadErr, errUnknownVersion) {
		t.Fatalf("LoadState() error = %v, want an unknown version error", loadErr)
	}
}
