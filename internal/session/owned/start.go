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
)

func Start(ctx context.Context, folder string) (*Session, error) {
	_, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("find claude on the PATH: %w", err)
	}

	sessionID, err := newID()
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(
		context.WithoutCancel(ctx), program, "-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-prompt-tool", "stdio",
	)
	cmd.Args = append(cmd.Args, "--session-id", sessionID)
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

	session, err := newSession(sessionID, folder, stdin, stdout, cmd.Wait, kill)
	if err != nil {
		kill()

		_ = cmd.Wait()

		return nil, err
	}

	err = session.awaitStart()
	if err != nil {
		session.Stop()

		return nil, fmt.Errorf("start the session: %w", err)
	}

	return session, nil
}

func newID() (string, error) {
	var raw [16]byte

	_, err := rand.Read(raw[:])
	if err != nil {
		return "", fmt.Errorf("make a session id: %w", err)
	}

	raw[6] = raw[6]&versionMask | versionBits
	raw[8] = raw[8]&variantMask | variantBits

	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:]), nil
}
