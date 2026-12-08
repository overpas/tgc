//go:build e2e

package e2e_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	hookPayload = `{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"%s",` +
		`"prompt":"hello"}`
	hookDeadline = 900 * time.Millisecond
	hookOpenWait = 3 * time.Second
	hookVerb     = "hook"
)

func TestDeskHookVerbAnswersNothingAndEndsAtOnceWithNoDaemon(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	if buildErr != nil {
		t.Fatalf("build failed: %v\n%s", buildErr, built)
	}

	warm := new(exec.Cmd)
	warm.Path = binDir + "/tgc"
	warm.Args = []string{warm.Path, hookVerb}

	warm.Env = append(os.Environ(), "HOME="+t.TempDir())
	warm.Stdin = strings.NewReader("")

	warmErr := warm.Run()
	if warmErr != nil {
		t.Fatalf("first run failed: %v", warmErr)
	}

	hook := new(exec.Cmd)
	hook.Path = binDir + "/tgc"
	hook.Args = []string{hook.Path, hookVerb}

	hook.Env = append(os.Environ(), "HOME="+t.TempDir())
	hook.Stdin = strings.NewReader(strings.Replace(hookPayload, "%s", "/work/app", 1))

	var stdout, stderr bytes.Buffer

	hook.Stdout = &stdout
	hook.Stderr = &stderr

	started := time.Now()
	err := hook.Run()
	elapsed := time.Since(started)

	if err != nil || stdout.Len() != 0 || stderr.Len() != 0 || elapsed > hookDeadline {
		t.Fatalf(
			"hook = %v after %v, stdout %q, stderr %q", err, elapsed, stdout.String(), stderr.String(),
		)
	}
}

func TestDeskHookVerbAnswersNothingAndEndsAtOnceWithADaemon(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.WriteFile(
			".claude/sessions/"+strconv.Itoa(os.Getpid())+".json",
			[]byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"sessionId":"s1","name":"Desk work",`+
				`"nameSource":"user","hostSessionId":"local_x"}`), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot := newFakeBotAPI()

	defer bot.Close()

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
	)

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	listening := false

	for range 500 {
		_, statErr := root.Stat("Library/Application Support/tgc/hook.sock")
		if statErr == nil {
			listening = true

			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if !listening {
		t.Fatal("tgc did not listen for hooks")
	}

	hook := new(exec.Cmd)
	hook.Path = binDir + "/tgc"
	hook.Args = []string{hook.Path, hookVerb}
	hook.Env = tgc.Env
	hook.Stdin = strings.NewReader(strings.Replace(hookPayload, "%s", project, 1))

	var stdout, stderr bytes.Buffer

	hook.Stdout = &stdout
	hook.Stderr = &stderr

	started := time.Now()
	hookErr := hook.Run()
	elapsed := time.Since(started)

	if hookErr != nil || stdout.Len() != 0 || stderr.Len() != 0 || elapsed > hookDeadline {
		t.Fatalf(
			"hook = %v after %v, stdout %q, stderr %q",
			hookErr, elapsed, stdout.String(), stderr.String(),
		)
	}
}

func TestDeskHookVerbEndsWhenStdinStaysOpen(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	if buildErr != nil {
		t.Fatalf("build failed: %v\n%s", buildErr, built)
	}

	warm := new(exec.Cmd)
	warm.Path = binDir + "/tgc"
	warm.Args = []string{warm.Path, hookVerb}

	warm.Env = append(os.Environ(), "HOME="+t.TempDir())
	warm.Stdin = strings.NewReader("")

	warmErr := warm.Run()
	if warmErr != nil {
		t.Fatalf("first run failed: %v", warmErr)
	}

	hook := new(exec.Cmd)
	hook.Path = binDir + "/tgc"
	hook.Args = []string{hook.Path, hookVerb}

	hook.Env = append(os.Environ(), "HOME="+t.TempDir())

	stdin, pipeErr := hook.StdinPipe()
	if pipeErr != nil {
		t.Fatal(pipeErr)
	}

	var stdout, stderr bytes.Buffer

	hook.Stdout = &stdout
	hook.Stderr = &stderr

	started := time.Now()

	startErr := hook.Start()
	if startErr != nil {
		t.Fatal(startErr)
	}

	_, _ = stdin.Write([]byte(`{"hook_event_name":"Stop"`))

	err := hook.Wait()
	elapsed := time.Since(started)

	if err != nil || stdout.Len() != 0 || stderr.Len() != 0 || elapsed > hookOpenWait {
		t.Fatalf(
			"hook = %v after %v, stdout %q, stderr %q", err, elapsed, stdout.String(), stderr.String(),
		)
	}
}
