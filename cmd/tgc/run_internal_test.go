package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestLockWithRetryWaitsForAnotherTgcToLetGo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	held, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() = %v", err)
	}

	_, refusedErr := lockWithRetry(t.Context(), dir, 1, time.Millisecond)

	released := time.AfterFunc(50*time.Millisecond, func() { _ = held.Release() })
	defer released.Stop()

	lock, waitedErr := lockWithRetry(t.Context(), dir, 20, 20*time.Millisecond)
	if waitedErr == nil {
		_ = lock.Release()
	}

	if !errors.Is(refusedErr, errRunning) || waitedErr != nil {
		t.Fatalf("lockWithRetry() = %v, %v, want a refusal with one try and a lock after the release",
			refusedErr, waitedErr)
	}
}

func TestLockWithRetryRefusesWhenAnotherTgcKeepsTheLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	held, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() = %v", err)
	}

	defer func() { _ = held.Release() }()

	_, err = lockWithRetry(t.Context(), dir, 3, time.Millisecond)

	if !errors.Is(err, errRunning) {
		t.Fatalf("lockWithRetry() = %v, want %v", err, errRunning)
	}
}

func TestRemoveReceivedFilesDeletesTheFilesOfEachSessionOfTheState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	project := t.TempDir()
	worktree := t.TempDir()

	paths := make([]string, 0, 2)

	for _, place := range [][2]string{{project, "s1"}, {worktree, "conversation-2"}} {
		path, saveErr := store.SaveFile(place[0], place[1], "a.txt", func(io.Writer) error { return nil })
		if saveErr != nil {
			t.Fatal(saveErr)
		}

		paths = append(paths, path)
	}

	err = dir.SaveState(store.State{
		Version: 0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0, CommunityAccessHash: 0,
		Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
		Projects: map[string]store.Project{}, Sessions: []store.Session{
			{
				ID: "s1", Folder: project, ChatID: 0, ThreadID: 0, TopicName: "", Status: store.StatusEnded,
				StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0,
				Prompted: false, Desk: false, ConversationID: "", WorkFolder: "",
			},
			{
				ID: "local_k", Folder: project, ChatID: 0, ThreadID: 0, TopicName: "",
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: false, Desk: true, ConversationID: "conversation-2",
				WorkFolder: worktree,
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveState() = %v", err)
	}

	err = removeReceivedFiles(dir)

	_, firstErr := os.Stat(paths[0])
	_, secondErr := os.Stat(paths[1])
	_, rootErr := os.Stat(filepath.Join(project, ".tgc-files"))

	if err != nil || !errors.Is(firstErr, os.ErrNotExist) || !errors.Is(secondErr, os.ErrNotExist) ||
		!errors.Is(rootErr, os.ErrNotExist) {
		t.Fatalf("removeReceivedFiles() = %v, stat %v, %v, %v, want every file gone",
			err, firstErr, secondErr, rootErr)
	}
}
