//go:build standin

package secret

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/overpas/tgc/internal/standin"
)

const hideSwitch = "TGC_STANDIN_NO_SECRET_STORE"

type Store struct{}

const (
	dirMode  = 0o700
	fileMode = 0o600
)

var errStandinRead = errors.New("the stand-in secret store fails the read")

const (
	readsFile   = "secret-reads"
	refusedFile = "secrets-refused"
	failedFile  = "secrets-failed"
)

func folder() (string, error) {
	root, err := standin.Dir()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "secrets"), nil
}

func (*Store) Set(name string, value []byte) error {
	dir, err := folder()
	if err != nil {
		return err
	}

	err = os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("make the stand-in secret store: %w", err)
	}

	err = os.WriteFile(filepath.Join(dir, name), value, fileMode)
	if err != nil {
		return fmt.Errorf("store %s: %w", name, err)
	}

	return nil
}

func (*Store) Get(name string) ([]byte, bool, error) {
	dir, err := folder()
	if err != nil {
		return nil, false, err
	}

	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("open the stand-in secret store: %w", err)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}

	err = failRead(name)
	if err != nil {
		return nil, false, err
	}

	err = recordRead(name)
	if err != nil {
		return nil, false, err
	}

	return data, true, nil
}

func (*Store) Has(name string) (bool, error) {
	dir, err := folder()
	if err != nil {
		return false, err
	}

	_, err = os.Stat(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("look for %s: %w", name, err)
	}

	return true, nil
}

func (*Store) Delete(name string) error {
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

func (*Store) Check() error {
	if os.Getenv(hideSwitch) != "" {
		return fmt.Errorf("%w: the stand-in hides the store", ErrNoStore)
	}

	return nil
}

func failRead(name string) error {
	refused, err := isNamedProgram(refusedFile)
	if err != nil {
		return err
	}

	if refused {
		return fmt.Errorf("read %s: %w", name, ErrRefused)
	}

	failed, err := isNamedProgram(failedFile)
	if err != nil {
		return err
	}

	if failed {
		return fmt.Errorf("read %s: %w", name, errStandinRead)
	}

	return nil
}

func isNamedProgram(file string) (bool, error) {
	dir, err := standin.Dir()
	if err != nil {
		return false, fmt.Errorf("find the stand-in folder: %w", err)
	}

	named, err := os.ReadFile(filepath.Join(dir, file))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("read the named program: %w", err)
	}

	program, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("find the program: %w", err)
	}

	content, err := os.ReadFile(program)
	if err != nil {
		return false, fmt.Errorf("read the program: %w", err)
	}

	sum := sha256.Sum256(content)

	return strings.TrimSpace(string(named)) == hex.EncodeToString(sum[:]), nil
}

func recordRead(name string) error {
	dir, err := standin.Dir()
	if err != nil {
		return fmt.Errorf("find the stand-in folder: %w", err)
	}

	verb := "run"
	if len(os.Args) > 1 {
		verb = os.Args[1]
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the stand-in folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(readsFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, fileMode)
	if err != nil {
		return fmt.Errorf("open the record of the reads: %w", err)
	}

	_, err = fmt.Fprintln(file, verb, name)

	err = errors.Join(err, file.Close())
	if err != nil {
		return fmt.Errorf("write the record of the reads: %w", err)
	}

	return nil
}
