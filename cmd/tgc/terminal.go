package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func (t terminal) isTerminal() bool {
	info, err := t.stdin.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (t terminal) readPassword(ctx context.Context) (string, error) {
	_, _ = fmt.Fprint(t.stdout, "Two-step password (not shown, not stored): ")

	if t.isTerminal() {
		hide := exec.CommandContext(ctx, "stty", "-echo")
		hide.Stdin = t.stdin
		_ = hide.Run()

		defer func() {
			show := exec.CommandContext(context.WithoutCancel(ctx), "stty", "echo")
			show.Stdin = t.stdin
			_ = show.Run()

			_, _ = fmt.Fprintln(t.stdout)
		}()
	}

	line, err := t.reader.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("read the password: %w", err)
	}

	return strings.TrimRight(line, "\r\n"), nil
}
