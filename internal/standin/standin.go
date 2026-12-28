//go:build standin

package standin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	dirMode    = 0o700
	recordMode = 0o600
)

func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(home, ".tgc-standin"), nil
}

func Record(name, line string) error {
	dir, err := Dir()
	if err != nil {
		return err
	}

	err = os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("make the stand-in folder: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the stand-in folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, recordMode)
	if err != nil {
		return fmt.Errorf("open the stand-in record: %w", err)
	}

	_, err = fmt.Fprintln(file, line)

	err = errors.Join(err, file.Close())
	if err != nil {
		return fmt.Errorf("write the stand-in record: %w", err)
	}

	return nil
}
