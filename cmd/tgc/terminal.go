package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func (t terminal) notify(message string) {
	_, _ = t.stdout.Write([]byte(message + "\n"))
}

func (t terminal) isTerminal() bool {
	info, err := t.stdin.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (t terminal) hideTyping(ctx context.Context) error {
	command := exec.CommandContext(ctx, "stty", "-echo")
	command.Stdin = t.stdin

	err := command.Run()
	if err != nil {
		return fmt.Errorf("run stty -echo: %w", err)
	}

	return nil
}

func (t terminal) showTyping(ctx context.Context) {
	command := exec.CommandContext(ctx, "stty", "echo")
	command.Stdin = t.stdin

	_ = command.Run()
}

func (t terminal) readPassword(ctx context.Context) (string, error) {
	_, _ = fmt.Fprint(t.stdout, "Two-step password (not shown, not stored): ")

	if t.isTerminal() {
		err := t.hideTyping(ctx)
		if err != nil {
			return "", fmt.Errorf("turn off the echo of the terminal: %w", err)
		}

		defer func() {
			t.showTyping(context.WithoutCancel(ctx))

			_, _ = fmt.Fprintln(t.stdout)
		}()
	}

	type answer struct {
		line string
		err  error
	}

	typed := make(chan answer, 1)

	go func() {
		line, err := t.reader.ReadString('\n')
		typed <- answer{line: line, err: err}
	}()

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("read the password: %w", ctx.Err())
	case got := <-typed:
		if got.err != nil && got.line == "" {
			return "", fmt.Errorf("read the password: %w", got.err)
		}

		return strings.TrimRight(got.line, "\r\n"), nil
	}
}

func (t terminal) readLine() string {
	line, _ := t.reader.ReadString('\n')

	if !t.isTerminal() {
		_, _ = fmt.Fprintln(t.stdout)
	}

	return strings.TrimSpace(line)
}
