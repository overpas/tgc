package owned

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"syscall"
)

const (
	program     = "claude"
	versionMask = 0x0f
	versionBits = 0x40
	variantMask = 0x3f
	variantBits = 0x80
	resumeFlag  = "--resume"
)

var errSessionID = errors.New("the id of the session is not valid")

func Start(ctx context.Context, folder, sessionID string) (*Session, error) {
	return launch(ctx, folder, false, sessionID)
}

func Continue(ctx context.Context, folder, sessionID string, prompted bool) (*Session, error) {
	return launch(ctx, folder, prompted, sessionID)
}

func identityArgs(resume bool, sessionID string) []string {
	if resume {
		return []string{resumeFlag, sessionID}
	}

	return []string{"--session-id", sessionID}
}

func CheckClaude() error {
	_, err := exec.LookPath(program)
	if err != nil {
		return fmt.Errorf("find claude on the PATH: %w", err)
	}

	return nil
}

func ClaudeCommand(ctx context.Context, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, program)
	command.Args = append(command.Args, args...)

	return command
}

func launch(ctx context.Context, folder string, resume bool, sessionID string) (*Session, error) {
	err := CheckClaude()
	if err != nil {
		return nil, err
	}

	cmd := ClaudeCommand(
		context.WithoutCancel(ctx), "-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-prompt-tool", "stdio",
	)
	cmd.Args = append(cmd.Args, identityArgs(resume, sessionID)...)
	cmd.Dir = folder
	cmd.SysProcAttr = new(syscall.SysProcAttr)
	cmd.SysProcAttr.Setpgid = true

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open the input of claude: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open the output of claude: %w", err)
	}

	err = cmd.Start()
	if err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}

	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

	session := newSession(sessionID, folder, stdin, stdout, cmd.Wait, kill)
	session.pid = cmd.Process.Pid

	err = session.initialize()
	if err != nil {
		session.Stop()

		return nil, fmt.Errorf("start the session: %w", err)
	}

	return session, nil
}

func NewID() (string, error) {
	var raw [16]byte

	_, err := rand.Read(raw[:])
	if err != nil {
		return "", fmt.Errorf("make a session id: %w", err)
	}

	raw[6] = raw[6]&versionMask | versionBits
	raw[8] = raw[8]&variantMask | variantBits

	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:]), nil
}

func WindowCommand(sessionID string, desktopApp bool) ([]string, error) {
	if !sessionIDPattern().MatchString(sessionID) {
		return nil, errSessionID
	}

	path, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("find claude on the PATH: %w", err)
	}

	if desktopApp {
		return []string{path, "--desktop", resumeFlag, sessionID}, nil
	}

	return []string{path, resumeFlag, sessionID}, nil
}

func sessionIDPattern() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
}
