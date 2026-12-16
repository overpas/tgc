//go:build standin

package background

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/overpas/tgc/internal/standin"
)

func record(name, line string) error {
	dir, err := standin.Dir()
	if err != nil {
		return err
	}

	err = os.MkdirAll(dir, privateDirMode)
	if err != nil {
		return fmt.Errorf("make the stand-in folder: %w", err)
	}

	file, err := openIn(filepath.Join(dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return fmt.Errorf("open the stand-in record: %w", err)
	}

	_, err = fmt.Fprintln(file, line)

	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return fmt.Errorf("write the stand-in record: %w", errors.Join(err, closeErr))
	}

	return nil
}

func Notify(_ context.Context, message string) error {
	return record("notifications", message)
}
