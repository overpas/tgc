//go:build linux

package background

import (
	"os"

	"github.com/overpas/tgc/internal/background/systemd"
)

func LogPath(home string) string {
	return systemd.LogPath(home, os.Getenv("XDG_STATE_HOME"))
}
