package attached

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectOfFindsTheMainFolderOfTheRepository(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	repository := filepath.Join(base, "repo")
	inside := filepath.Join(repository, "pkg", "deep")
	worktree := filepath.Join(base, "wt")
	loose := filepath.Join(base, "loose", "dir")
	gitdir := filepath.Join(repository, ".git", "worktrees", "wt")

	root, err := os.OpenRoot(base)

	for _, folder := range []string{"repo/.git/worktrees/wt", "repo/pkg/deep", "wt", "loose/dir"} {
		if err == nil {
			err = root.MkdirAll(folder, 0o750)
		}
	}

	if err == nil {
		err = root.WriteFile("wt/.git", []byte("gitdir: "+gitdir+"\n"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		folder string
		want   string
	}{
		{name: "folder inside a repository", folder: inside, want: repository},
		{name: "main folder of a repository", folder: repository, want: repository},
		{name: "worktree", folder: worktree, want: repository},
		{name: "folder outside git", folder: loose, want: loose},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := projectOf(test.folder)

			if got != test.want {
				t.Fatalf("projectOf(%q) = %q, want %q", test.folder, got, test.want)
			}
		})
	}
}
