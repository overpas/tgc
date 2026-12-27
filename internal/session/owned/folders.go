package owned

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	worktreeMarker  = "/.git/worktrees/"
	claudeWorktrees = "/.claude/worktrees/"
	recordHeadLines = 200
	gitEntry        = ".git"
	gitDirPrefix    = "gitdir:"
	branchPrefix    = "refs/heads/"
	noBranch        = ".invalid"
	shortIDLength   = 7
	minIDLength     = 40
)

var (
	ErrFolderGone    = errors.New("the folder no longer exists")
	ErrFolderUnknown = errors.New("the folder is not in the recent list")
)

type recent struct {
	folder  string
	changed time.Time
	exists  bool
}

func temporaryFolders() []string {
	folders := []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}

	temp := os.TempDir()
	folders = append(folders, temp)

	resolved, err := filepath.EvalSymlinks(temp)
	if err == nil {
		folders = append(folders, resolved)
	}

	return folders
}

func RecentFolders(home string, limit int) ([]string, error) {
	return recentFolders(home, limit, temporaryFolders())
}

func FindFolder(home string, match func(folder string) bool) (string, error) {
	return findFolder(home, temporaryFolders(), match)
}

func findFolder(home string, excluded []string, match func(folder string) bool) (string, error) {
	list, err := scanFolders(home, excluded)
	if err != nil {
		return "", err
	}

	for _, item := range list {
		if !match(item.folder) {
			continue
		}

		if !item.exists {
			return item.folder, ErrFolderGone
		}

		return item.folder, nil
	}

	return "", ErrFolderUnknown
}

func recentFolders(home string, limit int, excluded []string) ([]string, error) {
	list, err := scanFolders(home, excluded)
	if err != nil {
		return nil, err
	}

	folders := make([]string, 0, min(limit, len(list)))

	for _, item := range list {
		if item.exists && len(folders) < limit {
			folders = append(folders, item.folder)
		}
	}

	return folders, nil
}

func scanFolders(home string, excluded []string) ([]recent, error) {
	files, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("list the session records: %w", err)
	}

	latest := map[string]time.Time{}

	for _, file := range files {
		info, statErr := os.Stat(file)
		if statErr != nil {
			continue
		}

		folder := sessionFolder(file)
		if folder == "" {
			continue
		}

		folder = RepositoryOf(folder)
		if !isExcluded(folder, excluded) && info.ModTime().After(latest[folder]) {
			latest[folder] = info.ModTime()
		}
	}

	list := make([]recent, 0, len(latest))
	for folder, changed := range latest {
		info, statErr := os.Stat(folder)
		list = append(list, recent{
			folder: folder, changed: changed, exists: statErr == nil && info.IsDir(),
		})
	}

	slices.SortFunc(list, func(left, right recent) int {
		if order := right.changed.Compare(left.changed); order != 0 {
			return order
		}

		return strings.Compare(left.folder, right.folder)
	})

	return list, nil
}

func sessionFolder(file string) string {
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return ""
	}

	defer func() { _ = root.Close() }()

	handle, err := root.Open(filepath.Base(file))
	if err != nil {
		return ""
	}

	defer func() { _ = handle.Close() }()

	reader := bufio.NewReader(handle)

	for range recordHeadLines {
		line, readErr := reader.ReadString('\n')
		if strings.Contains(line, `"cwd"`) {
			node, parseErr := wire.Parse([]byte(line))
			if parseErr == nil && node.Key("cwd").Text() != "" {
				return node.Key("cwd").Text()
			}
		}

		if readErr != nil {
			break
		}
	}

	return ""
}

func RepositoryOf(folder string) string {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return removedWorktreeOwner(folder)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(gitEntry)
	if err != nil {
		return folder
	}

	target, found := strings.CutPrefix(strings.TrimSpace(string(data)), gitDirPrefix)
	if !found {
		return folder
	}

	repository, _, found := strings.Cut(strings.TrimSpace(target), worktreeMarker)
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

func IsTemporary(folder string) bool {
	return isExcluded(folder, temporaryFolders())
}

func isExcluded(folder string, excluded []string) bool {
	for _, prefix := range excluded {
		if folder == prefix || strings.HasPrefix(folder, strings.TrimRight(prefix, "/")+"/") {
			return true
		}
	}

	return false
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
