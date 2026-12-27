//go:build standin

package deskwindow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/overpas/tgc/internal/standin"
)

const (
	windowsFile = "desk-windows"
	failureFile = "desk-window-failure"
	windowsMode = 0o600
)

func Open(_ context.Context, target Target, folder string, command []string) error {
	dir, err := standin.Dir()
	if err != nil {
		return fmt.Errorf("find the stand-in folder: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the stand-in folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(windowsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, windowsMode)
	if err != nil {
		return fmt.Errorf("open the list of windows: %w", err)
	}

	name := "terminal"
	if target == DesktopApp {
		name = "desktop-app"
	}

	_, err = fmt.Fprintf(file, "%s %s %s\n", name, strings.Join(command, " "), folder)
	closeErr := file.Close()

	if err != nil || closeErr != nil {
		return fmt.Errorf("record the window: %w", errors.Join(err, closeErr))
	}

	failure, err := root.ReadFile(failureFile)
	if err == nil {
		return openError(strings.TrimSpace(string(failure)))
	}

	return nil
}
