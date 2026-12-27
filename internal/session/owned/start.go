package owned

import (
	"context"
	"crypto/rand"
	"fmt"
	"os/exec"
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

func Start(ctx context.Context, folder, sessionID string) (*Session, error) {
	return launch(ctx, folder, sessionID, sessionArgs(false, sessionID), nil)
}

func Continue(ctx context.Context, folder, sessionID string, prompted bool) (*Session, error) {
	return launch(ctx, folder, sessionID, sessionArgs(prompted, sessionID), nil)
}

func StartAssistant(
	ctx context.Context, folder, sessionID string, spec AssistantSpec,
) (*Session, error) {
	args, err := assistantArgs(sessionID, spec)
	if err != nil {
		return nil, err
	}

	session, err := launch(ctx, folder, sessionID, args, spec.Tools)
	if err != nil {
		return nil, err
	}

	session.setStartModel(assistantModel)

	return session, nil
}

func sessionArgs(resume bool, sessionID string, extra ...string) []string {
	identity := "--session-id"
	if resume {
		identity = resumeFlag
	}

	return append([]string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-prompt-tool", "stdio",
		identity, sessionID,
	}, extra...)
}

func CheckClaude() error {
	_, err := findClaude()

	return err
}

func findClaude() (string, error) {
	path, err := exec.LookPath(program)
	if err != nil {
		return "", fmt.Errorf("find claude on the PATH: %w", err)
	}

	return path, nil
}

func ClaudeCommand(ctx context.Context, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, program)
	command.Args = append(command.Args, args...)

	return command
}

func launch(
	ctx context.Context, folder, sessionID string, args []string, tools []Tool,
) (*Session, error) {
	err := CheckClaude()
	if err != nil {
		return nil, err
	}

	cmd := ClaudeCommand(context.WithoutCancel(ctx), args...)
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

	session.serveTools(tools)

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
