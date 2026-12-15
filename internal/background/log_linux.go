//go:build linux

package background

import (
	"os"
	"path/filepath"

	"github.com/overpas/tgc/internal/background/xdg"
)

const (
	logFolder = "tgc"
	logName   = "tgc.log"
)

func LogPath(home string) string {
	return filepath.Join(xdg.StateHome(home, os.Getenv(xdg.StateName)), logFolder, logName)
}
