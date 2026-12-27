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
	return isCharacterDevice(t.stdin)
}

func (t terminal) outputsToTerminal() bool {
	file, isFile := t.stdout.(*os.File)

	return isFile && isCharacterDevice(file)
}

func isCharacterDevice(file *os.File) bool {
	info, err := file.Stat()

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

	line, err := t.readLineOrStop(ctx)
	if err != nil && line == "" {
		return "", fmt.Errorf("read the password: %w", err)
	}

	return strings.TrimRight(line, "\r\n"), nil
}

func (t terminal) readAnswer(ctx context.Context) (string, bool, error) {
	line, err := t.readLineOrStop(ctx)
	if ctx.Err() != nil {
		return "", false, fmt.Errorf("read the answer: %w", ctx.Err())
	}

	if !t.isTerminal() || err != nil {
		_, _ = fmt.Fprintln(t.stdout)
	}

	return strings.TrimSpace(line), line == "" && err != nil, nil
}

func (t terminal) readLineOrStop(ctx context.Context) (string, error) {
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
		return "", fmt.Errorf("wait for the answer: %w", ctx.Err())
	case got := <-typed:
		if got.err != nil {
			return got.line, fmt.Errorf("read the line: %w", got.err)
		}

		return got.line, nil
	}
}

func (t terminal) readLine() string {
	line, _ := t.reader.ReadString('\n')

	if !t.isTerminal() {
		_, _ = fmt.Fprintln(t.stdout)
	}

	return strings.TrimSpace(line)
}
