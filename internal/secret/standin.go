//go:build standin

package secret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	dirMode  = 0o700
	fileMode = 0o600
)

func folder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(home, ".tgc-standin", "keychain"), nil
}

func Set(name string, value []byte) error {
	dir, err := folder()
	if err != nil {
		return err
	}

	err = os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("make the stand-in keychain: %w", err)
	}

	err = os.WriteFile(filepath.Join(dir, name), value, fileMode)
	if err != nil {
		return fmt.Errorf("store %s: %w", name, err)
	}

	return nil
}

func Get(name string) ([]byte, bool, error) {
	dir, err := folder()
	if err != nil {
		return nil, false, err
	}

	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("open the stand-in keychain: %w", err)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}

	return data, true, nil
}

func Delete(name string) error {
	dir, err := folder()
	if err != nil {
		return err
	}

	err = os.Remove(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete %s: %w", name, err)
	}

	return nil
}
