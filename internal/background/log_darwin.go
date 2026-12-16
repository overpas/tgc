//go:build darwin

package background

import "path/filepath"

const (
	logFolder = "Library/Logs/tgc"
	logName   = "tgc.log"
)

func LogPath(home string) string {
	return filepath.Join(home, logFolder, logName)
}
