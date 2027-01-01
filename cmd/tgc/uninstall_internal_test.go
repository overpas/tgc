package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/store"
)

func TestRemoveReceivedFilesDeletesTheFolderOfReceivedFilesOfEachSessionOfTheState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	project := t.TempDir()
	worktree := t.TempDir()

	sessions := []store.Session{
		{
			ID: "s1", Folder: project, ChatID: -100, ThreadID: 1, TopicName: "", Status: store.StatusEnded,
			StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0,
			Prompted: false, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
			WorkFolder: "", OwnerNamed: false,
			StatusLine: store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		},
		{
			ID: "local_k", Folder: project, ChatID: -100, ThreadID: 2, TopicName: "",
			Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
			ProgressMessageID: 0, Prompted: false, Desk: true, ConversationID: "conversation-2",
			StartID: "", FreshConversation: false,
			WorkFolder: worktree, OwnerNamed: false,
			StatusLine: store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		},
	}

	paths := make([]string, 0, len(sessions)+1)

	for _, session := range sessions {
		path, saveErr := received.Save(session, "a.txt", func(io.Writer) error { return nil })
		if saveErr != nil {
			t.Fatal(saveErr)
		}

		paths = append(paths, path)
	}

	oldTopic := filepath.Join(project, ".tgc-files", "-100_9", "old.txt")

	mkErr := os.MkdirAll(filepath.Dir(oldTopic), 0o700)
	if mkErr == nil {
		mkErr = os.WriteFile(oldTopic, []byte("old"), 0o600)
	}

	if mkErr != nil {
		t.Fatal(mkErr)
	}

	paths = append(paths, oldTopic)

	err = dir.SaveState(store.State{
		ArchivesSince: time.Time{},
		Version:       0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0, CommunityAccessHash: 0,
		Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
		Projects: map[string]store.Project{}, Sessions: sessions,
	})
	if err != nil {
		t.Fatalf("SaveState() = %v", err)
	}

	err = removeReceivedFiles(dir)

	_, oldErr := os.Stat(paths[2])
	_, rootErr := os.Stat(filepath.Join(project, ".tgc-files"))
	_, treeErr := os.Stat(filepath.Join(worktree, ".tgc-files"))

	if err != nil || !errors.Is(oldErr, os.ErrNotExist) || !errors.Is(rootErr, os.ErrNotExist) ||
		!errors.Is(treeErr, os.ErrNotExist) {
		t.Fatalf("removeReceivedFiles() = %v, stat %v, %v, %v, want no folder of received files",
			err, oldErr, rootErr, treeErr)
	}
}

func TestRemoveReceivedFilesReportsAStateThatCannotBeRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	config, mkErr := os.UserConfigDir()
	stateFolder := filepath.Join(config, "tgc")

	if mkErr == nil {
		mkErr = os.MkdirAll(stateFolder, 0o700)
	}

	if mkErr == nil {
		mkErr = os.WriteFile(filepath.Join(stateFolder, "state.json"), []byte("{not json"), 0o600)
	}

	if mkErr != nil {
		t.Fatal(mkErr)
	}

	err = removeReceivedFiles(dir)
	if err == nil {
		t.Fatal("removeReceivedFiles() = nil, want the error of the state that cannot be read")
	}
}
