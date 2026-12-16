//go:build e2e

package e2e_test

import (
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

func TestDeskTurnShowsTheProgressAtThePromptWithNoStopButton(t *testing.T) {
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
	pid := strconv.Itoa(os.Getpid())

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"s1","cwd":"`+project+`","kind":"interactive",`+
				`"entrypoint":"claude-desktop","name":"Desk work","nameSource":"user",`+
				`"hostSessionId":"local_x"}`), 0o600,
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

	for range 500 {
		_, statErr := root.Stat(hookSocketPath)
		if statErr == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	prompt := new(exec.Cmd)
	prompt.Path = binDir + "/tgc"
	prompt.Args = []string{prompt.Path, hookVerb}
	prompt.Env = tgc.Env
	prompt.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s1",` +
		`"cwd":"` + project + `","prompt":"` + deskPromptText + `"}`)

	promptErr := prompt.Run()

	bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	})

	progress := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 0 steps · 0:00")
	})

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, hookVerb}
	stop.Env = tgc.Env
	stop.Stdin = strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1","cwd":"` + project +
		`","last_assistant_message":"Nothing to change."}`)

	stopErr := stop.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == "Nothing to change."
	})

	done := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Done · 0 steps")
	})

	if promptErr != nil || stopErr != nil || len(progress.Buttons()) != 0 ||
		done.Params[keyMessageID] == nil {
		t.Fatalf("prompt hook = %v, stop hook = %v, buttons = %v, want a progress with no Stop button",
			promptErr, stopErr, progress.Buttons())
	}
}
