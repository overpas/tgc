package received

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestSaveMakesAnIgnoredFolderOnlyTheOwnerCanRead(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: -100, ThreadID: 7, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	path, err := Save(session, "log.txt", func(destination io.Writer) error {
		_, writeErr := io.WriteString(destination, "content")
		if writeErr != nil {
			return fmt.Errorf("write: %w", writeErr)
		}

		return nil
	})

	tree, treeErr := os.OpenRoot(project)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	defer func() { _ = tree.Close() }()

	content, readErr := tree.ReadFile(".tgc-files/-100_7/log.txt")
	ignore, ignoreErr := tree.ReadFile(".tgc-files/.gitignore")
	root, rootErr := os.Stat(filepath.Join(project, ".tgc-files"))
	folder, folderErr := os.Stat(filepath.Join(project, ".tgc-files", "-100_7"))
	saved, savedErr := os.Stat(path)

	for _, got := range []error{err, readErr, ignoreErr, rootErr, folderErr, savedErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	if path != filepath.Join(project, ".tgc-files", "-100_7", "log.txt") ||
		string(content) != "content" || string(ignore) != "*\n" {
		t.Fatalf("path %q, content %q, ignore %q", path, content, ignore)
	}

	if root.Mode().Perm() != 0o700 || folder.Mode().Perm() != 0o700 || saved.Mode().Perm() != 0o600 {
		t.Fatalf("modes = %v, %v, %v, want 700, 700, 600", root.Mode(), folder.Mode(), saved.Mode())
	}
}

func TestSaveUsesTheWorkFolderOfASession(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	worktree := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        worktree,
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	path, err := Save(session, "a.txt", func(io.Writer) error { return nil })

	if err != nil || path != filepath.Join(worktree, ".tgc-files", "1_2", "a.txt") {
		t.Fatalf("Save() = %q, %v, want a path in the work folder", path, err)
	}
}

func TestSaveRefusesASessionWithoutAFolder(t *testing.T) {
	t.Parallel()

	_, err := Save(store.Session{
		ID: "", Folder: "", ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}, "a.txt", func(io.Writer) error { return nil })
	if err == nil {
		t.Fatal("Save() = nil, want an error")
	}
}

func TestSaveKeepsAFileThatHasTheSameName(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	paths := make([]string, 0, 3)

	for _, text := range []string{"one", "two", "three"} {
		path, err := Save(session, "report.final.pdf", func(destination io.Writer) error {
			_, writeErr := io.WriteString(destination, text)
			if writeErr != nil {
				return fmt.Errorf("write: %w", writeErr)
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		paths = append(paths, filepath.Base(path))
	}

	tree, treeErr := os.OpenRoot(project)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	defer func() { _ = tree.Close() }()

	first, firstErr := tree.ReadFile(".tgc-files/1_2/report.final.pdf")
	third, thirdErr := tree.ReadFile(".tgc-files/1_2/report.final (3).pdf")

	if firstErr != nil || thirdErr != nil || string(first) != "one" || string(third) != "three" ||
		strings.Join(paths, "|") != "report.final.pdf|report.final (2).pdf|report.final (3).pdf" {
		t.Fatalf("paths = %v, first %q, third %q", paths, first, third)
	}
}

func TestSaveRemovesAFileThatFailsToWrite(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	failure := io.ErrUnexpectedEOF

	_, err := Save(
		store.Session{
			ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
			Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
			ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
			FreshConversation: false,
			WorkFolder:        "",
			OwnerNamed:        false,
			StatusLine: store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		}, "a.bin",
		func(io.Writer) error { return failure },
	)

	entries, readErr := os.ReadDir(filepath.Join(project, ".tgc-files", "1_2"))

	if !errors.Is(err, failure) || readErr != nil || len(entries) != 0 {
		t.Fatalf("Save() = %v, entries %v (%v), want the error and no file", err, entries, readErr)
	}
}

func TestCleanNameKeepsOnlyTheBaseName(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"../../etc/passwd": "passwd",
		"..\\win\\a.txt":   "a.txt",
		".hidden":          "hidden",
		"...":              "",
		"  spaced name.md": "spaced name.md",
		"a\x00b.txt":       "ab.txt",
		"plain.png":        "plain.png",
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := CleanName(name); got != want {
				t.Fatalf("CleanName(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

func TestRemoveTopicDeletesTheFolderOfOneTopicAndTheEmptyRoot(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	first := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 1, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	second := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	for _, session := range []store.Session{first, second} {
		_, err := Save(session, "a.txt", func(io.Writer) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
	}

	firstErr := RemoveTopic(first, nil)
	_, stillThere := os.Stat(filepath.Join(project, ".tgc-files", "1_2", "a.txt"))
	_, goneOne := os.Stat(filepath.Join(project, ".tgc-files", "1_1"))
	secondErr := RemoveTopic(second, nil)
	_, goneRoot := os.Stat(filepath.Join(project, ".tgc-files"))

	if firstErr != nil || secondErr != nil || stillThere != nil ||
		!errors.Is(goneOne, os.ErrNotExist) || !errors.Is(goneRoot, os.ErrNotExist) {
		t.Fatalf("errors %v, %v, %v, %v, %v", firstErr, secondErr, stillThere, goneOne, goneRoot)
	}
}

func TestRemoveTopicDeletesTheFilesOfTheFolderThatTheSessionLeft(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	worktree := t.TempDir()
	before := store.Session{
		ID: "conv-1", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	after := store.Session{
		ID: "conv-2", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        worktree,
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	_, err := Save(before, "a.txt", func(io.Writer) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	_, err = Save(after, "b.txt", func(io.Writer) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	removeErr := RemoveTopic(after, nil)
	_, inProject := os.Stat(filepath.Join(project, ".tgc-files"))
	_, inWorktree := os.Stat(filepath.Join(worktree, ".tgc-files"))

	if removeErr != nil || !errors.Is(inProject, os.ErrNotExist) ||
		!errors.Is(inWorktree, os.ErrNotExist) {
		t.Fatalf("errors %v, %v, %v, want both folders gone", removeErr, inProject, inWorktree)
	}
}

func TestRemoveTopicAcceptsAFolderThatIsGone(t *testing.T) {
	t.Parallel()

	err := RemoveTopic(store.Session{
		ID: "", Folder: filepath.Join(t.TempDir(), "missing"), ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}, nil)
	if err != nil {
		t.Fatalf("RemoveTopic() = %v, want no error", err)
	}
}

func TestDiscardRemovesTheFilesOfAGroup(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	path, err := Save(session, "a.txt", func(io.Writer) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	Discard([]string{path})

	_, statErr := os.Stat(path)
	if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Stat() = %v, want the file gone", statErr)
	}
}

func TestRemoveTopicDeletesTheFilesOfAWorktreeThatTheSessionLeft(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	first := t.TempDir()
	second := t.TempDir()
	inFirst := store.Session{
		ID: "conv", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: true, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        first,
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	inSecond := inFirst
	inSecond.WorkFolder = second

	firstPath, firstErr := Save(inFirst, "a.txt", func(io.Writer) error { return nil })
	secondPath, secondErr := Save(inSecond, "b.txt", func(io.Writer) error { return nil })

	removeErr := RemoveTopic(inSecond, []string{filepath.Dir(firstPath), filepath.Dir(secondPath)})
	_, inFirstErr := os.Stat(filepath.Join(first, ".tgc-files"))
	_, inSecondErr := os.Stat(filepath.Join(second, ".tgc-files"))

	if firstErr != nil || secondErr != nil || removeErr != nil ||
		!errors.Is(inFirstErr, os.ErrNotExist) || !errors.Is(inSecondErr, os.ErrNotExist) {
		t.Fatalf("errors %v, %v, %v, %v, %v, want both worktrees clean",
			firstErr, secondErr, removeErr, inFirstErr, inSecondErr)
	}
}

func TestDiscardRemovesTheEmptyFoldersAboveTheFiles(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	path, err := Save(session, "a.txt", func(io.Writer) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	Discard([]string{path})

	_, statErr := os.Stat(filepath.Join(project, ".tgc-files"))
	if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Stat() = %v, want the received folder gone", statErr)
	}
}

func TestDiscardKeepsTheFolderOfAnotherFile(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	session := store.Session{
		ID: "", Folder: project, ChatID: 1, ThreadID: 2, TopicName: "",
		Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
		ProgressMessageID: 0, Prompted: false, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	kept, keptErr := Save(session, "a.txt", func(io.Writer) error { return nil })
	dropped, droppedErr := Save(session, "b.txt", func(io.Writer) error { return nil })

	Discard([]string{dropped})

	_, statErr := os.Stat(kept)
	if keptErr != nil || droppedErr != nil || statErr != nil {
		t.Fatalf("errors %v, %v, %v, want the other file to stay", keptErr, droppedErr, statErr)
	}
}

func TestDropRootRestoresTheIgnoreFileWhenAnotherTopicFolderIsThere(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	root := filepath.Join(project, ".tgc-files")

	mkdirErr := os.MkdirAll(filepath.Join(root, "1_2"), 0o700)
	writeErr := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*\n"), 0o600)

	dropErr := dropRoot(root)

	tree, treeErr := os.OpenRoot(project)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	defer func() { _ = tree.Close() }()

	content, readErr := tree.ReadFile(".tgc-files/.gitignore")

	if mkdirErr != nil || writeErr != nil || dropErr != nil || readErr != nil ||
		string(content) != "*\n" {
		t.Fatalf("errors %v, %v, %v, %v, content %q, want the ignore file restored",
			mkdirErr, writeErr, dropErr, readErr, content)
	}
}
