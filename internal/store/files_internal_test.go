package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveFileMakesAnIgnoredFolderOnlyTheOwnerCanRead(t *testing.T) {
	t.Parallel()

	project := t.TempDir()

	path, err := SaveFile(project, "s1", "log.txt", func(destination io.Writer) error {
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

	content, readErr := tree.ReadFile(".tgc-files/s1/log.txt")
	ignore, ignoreErr := tree.ReadFile(".tgc-files/.gitignore")
	root, rootErr := os.Stat(filepath.Join(project, ".tgc-files"))
	owner, ownerErr := os.Stat(filepath.Join(project, ".tgc-files", "s1"))
	saved, savedErr := os.Stat(path)

	for _, got := range []error{err, readErr, ignoreErr, rootErr, ownerErr, savedErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	if path != filepath.Join(project, ".tgc-files", "s1", "log.txt") || string(content) != "content" ||
		string(ignore) != "*\n" {
		t.Fatalf("path %q, content %q, ignore %q", path, content, ignore)
	}

	if root.Mode().Perm() != 0o700 || owner.Mode().Perm() != 0o700 || saved.Mode().Perm() != 0o600 {
		t.Fatalf("modes = %v, %v, %v, want 700, 700, 600", root.Mode(), owner.Mode(), saved.Mode())
	}
}

func TestSaveFileKeepsAFileThatHasTheSameName(t *testing.T) {
	t.Parallel()

	project := t.TempDir()

	paths := make([]string, 0, 3)

	for _, text := range []string{"one", "two", "three"} {
		path, err := SaveFile(project, "s1", "report.final.pdf", func(destination io.Writer) error {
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

	first, firstErr := tree.ReadFile(".tgc-files/s1/report.final.pdf")
	third, thirdErr := tree.ReadFile(".tgc-files/s1/report.final (3).pdf")

	if firstErr != nil || thirdErr != nil || string(first) != "one" || string(third) != "three" ||
		strings.Join(paths, "|") != "report.final.pdf|report.final (2).pdf|report.final (3).pdf" {
		t.Fatalf("paths = %v, first %q, third %q", paths, first, third)
	}
}

func TestSaveFileRemovesAFileThatFailsToWrite(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	failure := io.ErrUnexpectedEOF

	_, err := SaveFile(project, "s1", "a.bin", func(io.Writer) error { return failure })

	entries, readErr := os.ReadDir(filepath.Join(project, ".tgc-files", "s1"))

	if !errors.Is(err, failure) || readErr != nil || len(entries) != 0 {
		t.Fatalf("SaveFile() = %v, entries %v (%v), want the error and no file", err, entries, readErr)
	}
}

func TestCleanFileNameKeepsOnlyTheBaseName(t *testing.T) {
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

			if got := CleanFileName(name); got != want {
				t.Fatalf("CleanFileName(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

func TestRemoveFilesDeletesTheFolderOfOneSessionAndTheEmptyRoot(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	save := func(owner string) {
		_, err := SaveFile(project, owner, "a.txt", func(io.Writer) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
	}

	save("s1")
	save("s2")

	firstErr := RemoveFiles(project, "s1")
	_, stillThere := os.Stat(filepath.Join(project, ".tgc-files", "s2", "a.txt"))
	_, goneOne := os.Stat(filepath.Join(project, ".tgc-files", "s1"))
	secondErr := RemoveFiles(project, "s2")
	_, goneRoot := os.Stat(filepath.Join(project, ".tgc-files"))
	unsafeErr := RemoveFiles(project, "..")

	if firstErr != nil || secondErr != nil || stillThere != nil || unsafeErr == nil ||
		!errors.Is(goneOne, os.ErrNotExist) || !errors.Is(goneRoot, os.ErrNotExist) {
		t.Fatalf("errors %v, %v, %v, %v, %v, %v",
			firstErr, secondErr, stillThere, goneOne, goneRoot, unsafeErr)
	}
}

func TestRemoveFilesAcceptsAFolderThatIsGone(t *testing.T) {
	t.Parallel()

	err := RemoveFiles(filepath.Join(t.TempDir(), "missing"), "s1")
	if err != nil {
		t.Fatalf("RemoveFiles() = %v, want no error", err)
	}
}
