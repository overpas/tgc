//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunStopsWhenTelegramRefusesTheToken(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)

	err = errors.Join(
		err,
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	bot := newFakeBotAPI()
	defer bot.Close()

	bot.refuseToken = true

	var output bytes.Buffer

	run := new(exec.Cmd)
	run.Path = binDir + "/tgc"
	run.Args = []string{run.Path}

	run.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
	)
	run.Stdout = &output
	run.Stderr = &output

	err = run.Start()
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() { done <- run.Wait() }()

	var runErr error

	timedOut := false

	select {
	case runErr = <-done:
	case <-time.After(20 * time.Second):
		timedOut = true

		_ = run.Process.Kill()
		runErr = <-done
	}

	if runErr == nil || timedOut || !strings.Contains(output.String(), "refuses the bot token") {
		t.Fatalf("tgc = %v, want an exit with the message about the token:\n%s", runErr, &output)
	}
}
