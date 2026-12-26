package speech

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const (
	workFolder     = "work"
	folderMode     = 0o700
	fileMode       = 0o600
	workLimit      = 10 * time.Minute
	programLinger  = 5 * time.Second
	whisperProgram = "whisper-cli"
	ffmpegProgram  = "ffmpeg"
	convertProgram = "afconvert"
	sayProgram     = "say"
	espeakProgram  = "espeak-ng"
	brewProgram    = "brew"
	macOS          = "darwin"
)

var (
	ErrNoWords      = errors.New("no words in the recording")
	errTooLong      = errors.New("the work took too long")
	errModelMissing = errors.New("the speech model is missing, run tgc voice on")
)

type MissingProgramError struct {
	Program string
}

func (e MissingProgramError) Error() string {
	return "the program " + e.Program + " is missing"
}

type Toolkit struct {
	folder string
	system string
	models []model
	look   func(name string) (string, bool)
	busy   chan struct{}
}

func New(folder string) *Toolkit {
	return &Toolkit{
		folder: folder, system: runtime.GOOS, models: defaultModels(), look: findProgram,
		busy: make(chan struct{}, 1),
	}
}

func findProgram(name string) (string, bool) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, true
	}

	for _, folder := range []string{
		"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin",
	} {
		path, err = exec.LookPath(filepath.Join(folder, name))
		if err == nil {
			return path, true
		}
	}

	return "", false
}

func (t *Toolkit) Clean() error {
	err := os.RemoveAll(filepath.Join(t.folder, workFolder))
	if err != nil {
		return fmt.Errorf("remove the work folder: %w", err)
	}

	return nil
}

func (t *Toolkit) has(name string) bool {
	_, found := t.look(name)

	return found
}

func (t *Toolkit) run(
	ctx context.Context, name string, stdout, stderr io.Writer, args ...string,
) error {
	path, found := t.look(name)
	if !found {
		return MissingProgramError{Program: name}
	}

	command := new(exec.Cmd)
	command.Path = path
	command.Args = append([]string{path}, args...)
	command.Stdout = stdout
	command.Stderr = stderr
	command.WaitDelay = programLinger

	err := runUntilDone(ctx, command)

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errTooLong
	case ctx.Err() != nil:
		return fmt.Errorf("stop %s: %w", name, ctx.Err())
	case err != nil:
		return fmt.Errorf("%s failed: %w", name, err)
	}

	return nil
}

func (t *Toolkit) newWorkFolder() (string, error) {
	work := filepath.Join(t.folder, workFolder)

	err := os.MkdirAll(work, folderMode)
	if err != nil {
		return "", fmt.Errorf("make the work folder: %w", err)
	}

	folder, err := os.MkdirTemp(work, "call-*")
	if err != nil {
		return "", fmt.Errorf("make the work folder: %w", err)
	}

	return folder, nil
}

func runUntilDone(ctx context.Context, command *exec.Cmd) error {
	if ctx.Err() != nil {
		return fmt.Errorf("start the program: %w", ctx.Err())
	}

	err := command.Start()
	if err != nil {
		return fmt.Errorf("start the program: %w", err)
	}

	stop := context.AfterFunc(ctx, func() { _ = command.Process.Kill() })
	defer stop()

	err = command.Wait()
	if err != nil {
		return fmt.Errorf("run the program: %w", err)
	}

	return nil
}

func keepPrivate(path string) error {
	err := os.Chmod(path, fileMode)
	if err != nil {
		return fmt.Errorf("protect a work file: %w", err)
	}

	return nil
}
