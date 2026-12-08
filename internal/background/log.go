package background

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	logFolder   = "Library/Logs/tgc"
	logName     = "tgc.log"
	keepDivisor = 2
	logLimit    = 1 << 20
)

func LogPath(home string) string {
	return filepath.Join(home, logFolder, logName)
}

func RemoveLog(home string) error {
	err := os.RemoveAll(filepath.Dir(LogPath(home)))
	if err != nil {
		return fmt.Errorf("delete the log: %w", err)
	}

	return nil
}

func TrimLog(home string) error {
	return trimLog(LogPath(home), logLimit)
}

func trimLog(path string, limit int64) error {
	file, err := openIn(path, os.O_RDWR)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("open the log: %w", err)
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("read the size of the log: %w", err)
	}

	if info.Size() <= limit {
		return nil
	}

	keep := limit / keepDivisor
	tail := make([]byte, keep)

	_, err = file.ReadAt(tail, info.Size()-keep)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read the log: %w", err)
	}

	err = file.Truncate(0)
	if err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	_, err = file.WriteAt(tail, 0)
	if err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	return nil
}
