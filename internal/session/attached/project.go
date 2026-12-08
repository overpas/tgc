package attached

import (
	"os"
	"path/filepath"

	"github.com/overpas/tgc/internal/session/owned"
)

func projectOf(folder string) string {
	for current := folder; ; current = filepath.Dir(current) {
		_, err := os.Stat(filepath.Join(current, ".git"))
		if err == nil {
			return owned.RepositoryOf(current)
		}

		if filepath.Dir(current) == current {
			return folder
		}
	}
}
