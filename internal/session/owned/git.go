package owned

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	worktreeMarker  = "/.git/worktrees/"
	claudeWorktrees = "/.claude/worktrees/"
	gitEntry        = ".git"
	gitDirPrefix    = "gitdir:"
	branchPrefix    = "refs/heads/"
	noBranch        = ".invalid"
	shortIDLength   = 7
	minIDLength     = 40
)

func RepositoryOf(folder string) string {
	_, err := os.Stat(folder)
	if err != nil {
		return removedWorktreeOwner(folder)
	}

	repository, _, found := strings.Cut(linkedGitFolder(folder), worktreeMarker)
	if !found || repository == "" {
		return folder
	}

	return repository
}

func removedWorktreeOwner(folder string) string {
	repository, name, found := strings.Cut(folder, claudeWorktrees)
	if !found || repository == "" || name == "" || strings.Contains(name, "/") {
		return folder
	}

	return repository
}

func BranchOf(folder string) string {
	if folder == "" {
		return ""
	}

	for current := folder; ; current = filepath.Dir(current) {
		entry := filepath.Join(current, gitEntry)

		info, err := os.Stat(entry)
		if err == nil && info.IsDir() {
			return headOf(entry)
		}

		if err == nil {
			return headOf(linkedGitFolder(current))
		}

		if filepath.Dir(current) == current {
			return ""
		}
	}
}

func linkedGitFolder(folder string) string {
	target, found := strings.CutPrefix(fileIn(folder, gitEntry), gitDirPrefix)
	if !found {
		return ""
	}

	target = strings.TrimSpace(target)
	if filepath.IsAbs(target) {
		return target
	}

	return filepath.Join(folder, target)
}

func headOf(gitFolder string) string {
	head := fileIn(gitFolder, "HEAD")

	reference, symbolic := strings.CutPrefix(head, "ref: ")
	if !symbolic {
		return shortID(head)
	}

	branch, local := strings.CutPrefix(reference, branchPrefix)
	if !local || branch == noBranch {
		return ""
	}

	return branch
}

func shortID(head string) string {
	if len(head) < minIDLength || strings.Trim(head, "0123456789abcdef") != "" {
		return ""
	}

	return head[:shortIDLength]
}

func fileIn(folder, name string) string {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return ""
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(data))
}
