package store_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/store"
)

func TestSaveStateKeepsOldFileWhenWriteFails(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := store.At(path)
	if err != nil {
		t.Fatal(err)
	}

	var first store.State

	first.OwnerID = 7
	first.Projects = map[string]store.Project{"/a": {BotChatID: 1, BotAdded: false, Linked: false}}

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

	var second store.State

	second.OwnerID = 8

	saveErr := dir.SaveState(second)
	if saveErr == nil {
		t.Fatal("SaveState succeeded in a read-only folder")
	}

	got, found, err := dir.LoadState()
	if err != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, err)
	}

	if got.OwnerID != 7 || got.Projects["/a"].BotChatID != 1 {
		t.Fatalf("state = %+v, want the first state", got)
	}
}

func TestLoadStateRoundTrip(t *testing.T) {
	t.Parallel()

	dir, err := store.At(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	_, found, err := dir.LoadState()
	if err != nil || found {
		t.Fatalf("empty LoadState() = %v, %v", found, err)
	}

	want := store.State{
		Version: 0, OwnerID: 7, BotUserName: "b_bot", BotID: 3, CommunityChannelID: 4,
		GroupChannelID: 5, GroupBotAdded: true, MainLinked: true,
		Projects: map[string]store.Project{"/p": {BotChatID: 9, BotAdded: true, Linked: false}},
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
		got.BotID != want.BotID || got.CommunityChannelID != want.CommunityChannelID ||
		got.GroupChannelID != want.GroupChannelID || !got.GroupBotAdded || !got.MainLinked ||
		got.Projects["/p"] != want.Projects["/p"] {
		t.Fatalf("state = %+v, want %+v", got, want)
	}
}

func TestLoadStateRefusesUnknownVersion(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir, err := store.At(path)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(path, "state.json"), []byte(`{"version":99}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _, loadErr := dir.LoadState()

	if !errors.Is(loadErr, store.ErrUnknownVersion) {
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

			dir, err := store.At(path)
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
				if !errors.Is(loadErr, store.ErrSetting) || !strings.Contains(loadErr.Error(), "folders") {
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

	dir, err := store.At(path)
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

	dir, err := store.At(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	first, err := dir.Lock()
	if err != nil {
		t.Fatal(err)
	}

	_, secondErr := dir.Lock()

	if !errors.Is(secondErr, store.ErrLocked) {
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
