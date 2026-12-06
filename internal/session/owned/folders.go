package owned

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const worktreeMarker = "/.git/worktrees/"

type recent struct {
	folder  string
	changed time.Time
}

func TemporaryFolders() []string {
	folders := []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}

	temp := os.TempDir()
	folders = append(folders, temp)

	resolved, err := filepath.EvalSymlinks(temp)
	if err == nil {
		folders = append(folders, resolved)
	}

	return folders
}

func RecentFolders(home string, limit int, excluded []string) ([]string, error) {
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

		folder = repositoryOf(folder)
		if usable(folder, excluded) && info.ModTime().After(latest[folder]) {
			latest[folder] = info.ModTime()
		}
	}

	list := make([]recent, 0, len(latest))
	for folder, changed := range latest {
		list = append(list, recent{folder: folder, changed: changed})
	}

	slices.SortFunc(list, func(left, right recent) int {
		if order := right.changed.Compare(left.changed); order != 0 {
			return order
		}

		return strings.Compare(left.folder, right.folder)
	})

	folders := make([]string, 0, min(limit, len(list)))
	for _, item := range list[:min(limit, len(list))] {
		folders = append(folders, item.folder)
	}

	return folders, nil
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

	for range 200 {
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

func repositoryOf(folder string) string {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return folder
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(".git")
	if err != nil {
		return folder
	}

	target, found := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !found {
		return folder
	}

	repository, _, found := strings.Cut(strings.TrimSpace(target), worktreeMarker)
	if !found || repository == "" {
		return folder
	}

	return repository
}

func usable(folder string, excluded []string) bool {
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return false
	}

	for _, prefix := range excluded {
		if folder == prefix || strings.HasPrefix(folder, strings.TrimRight(prefix, "/")+"/") {
			return false
		}
	}

	return true
}
