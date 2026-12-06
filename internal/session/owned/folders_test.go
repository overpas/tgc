package owned_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

func TestRecentFoldersListsNewestFirstWithRules(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	home := filepath.Join(root, "home")
	work := filepath.Join(root, "work")
	scratch := filepath.Join(root, "scratch")

	for _, folder := range []string{
		filepath.Join(work, "alpha"), filepath.Join(work, "beta"), filepath.Join(work, "gamma"),
		filepath.Join(work, "alpha", ".claude", "worktrees", "feature"), scratch,
		filepath.Join(home, ".claude", "projects", "p1"),
	} {
		err := os.MkdirAll(folder, 0o750)
		if err != nil {
			t.Fatal(err)
		}
	}

	err := os.WriteFile(
		filepath.Join(work, "alpha", ".claude", "worktrees", "feature", ".git"),
		[]byte("gitdir: "+filepath.Join(work, "alpha")+"/.git/worktrees/feature\n"), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	records := []struct {
		name    string
		cwd     string
		changed time.Time
	}{
		{
			name: "a", changed: now.Add(-1 * time.Hour),
			cwd: filepath.Join(work, "alpha", ".claude", "worktrees", "feature"),
		},
		{name: "b", cwd: filepath.Join(work, "beta"), changed: now.Add(-2 * time.Hour)},
		{name: "c", cwd: filepath.Join(work, "gone"), changed: now.Add(-30 * time.Minute)},
		{name: "d", cwd: scratch, changed: now.Add(-10 * time.Minute)},
		{name: "e", cwd: filepath.Join(work, "gamma"), changed: now.Add(-3 * time.Hour)},
		{name: "f", cwd: filepath.Join(work, "alpha"), changed: now.Add(-5 * time.Hour)},
	}

	for _, record := range records {
		path := filepath.Join(home, ".claude", "projects", "p1", record.name+".jsonl")
		content := `{"type":"summary"}` + "\n" +
			`{"type":"user","cwd":"` + record.cwd + `","sessionId":"s"}` + "\n"

		writeErr := os.WriteFile(path, []byte(content), 0o600)
		if writeErr != nil {
			t.Fatal(writeErr)
		}

		writeErr = os.Chtimes(path, record.changed, record.changed)
		if writeErr != nil {
			t.Fatal(writeErr)
		}
	}

	all, err := owned.RecentFolders(home, 10, []string{scratch})
	if err != nil {
		t.Fatal(err)
	}

	limited, err := owned.RecentFolders(home, 2, []string{scratch})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		filepath.Join(work, "alpha"), filepath.Join(work, "beta"), filepath.Join(work, "gamma"),
	}

	if !reflect.DeepEqual(all, want) {
		t.Fatalf("RecentFolders() = %v, want %v", all, want)
	}

	if !reflect.DeepEqual(limited, want[:2]) {
		t.Fatalf("RecentFolders() with a limit of 2 = %v, want %v", limited, want[:2])
	}
}
