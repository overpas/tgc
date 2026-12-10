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
	"syscall"
	"testing"
	"time"
)

const (
	approvalsAskPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"%s",` +
		`"tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	approvalsDonePayload = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"%s",` +
		`"tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	approvalsAllowOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"allow"}}}`
	approvalsRefuseOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"deny","message":"The owner refused this."}}}`
	approvalsRequestText = "The session asks to use Bash:\nrm -rf build"
	approvalsExitWait    = 20 * time.Second
)

func TestDeskApprovalsAllowFromThePhoneGivesTheApprovalToClaudeCode(t *testing.T) {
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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

	group := bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	}).Chat()

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	ask := new(exec.Cmd)
	ask.Path = binDir + "/tgc"
	ask.Args = []string{ask.Path, hookVerb, askWord}
	ask.Env = tgc.Env
	ask.Stdin = strings.NewReader(strings.Replace(approvalsAskPayload, "%s", project, 1))

	var stdout bytes.Buffer

	ask.Stdout = &stdout

	startErr := errors.Join(promptErr, stepErr, ask.Start())
	if startErr != nil {
		t.Fatalf("hooks = %v", startErr)
	}

	defer func() { _ = ask.Process.Kill() }()

	finished := make(chan error, 1)

	go func() { finished <- ask.Wait() }()

	request := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == approvalsRequestText &&
			len(call.Buttons()) > 0
	})

	bot.Tap(group, deskThreadID, ownerID, 1, request.Buttons()[0][0].Data)

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), approvalsRequestText) &&
			strings.HasSuffix(call.Text(), "Allowed.")
	})

	if waitErr != nil || stdout.String() != approvalsAllowOutput {
		t.Fatalf("the waiting hook = %v, output %q", waitErr, stdout.String())
	}
}

func TestDeskApprovalsRefuseFromThePhoneGivesTheRefusalToClaudeCode(t *testing.T) {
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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

	group := bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	}).Chat()

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	ask := new(exec.Cmd)
	ask.Path = binDir + "/tgc"
	ask.Args = []string{ask.Path, hookVerb, askWord}
	ask.Env = tgc.Env
	ask.Stdin = strings.NewReader(strings.Replace(approvalsAskPayload, "%s", project, 1))

	var stdout bytes.Buffer

	ask.Stdout = &stdout

	startErr := errors.Join(promptErr, stepErr, ask.Start())
	if startErr != nil {
		t.Fatalf("hooks = %v", startErr)
	}

	defer func() { _ = ask.Process.Kill() }()

	finished := make(chan error, 1)

	go func() { finished <- ask.Wait() }()

	request := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == approvalsRequestText &&
			len(call.Buttons()) > 0
	})

	bot.Tap(group, deskThreadID, ownerID, 1, request.Buttons()[0][1].Data)

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), approvalsRequestText) &&
			strings.HasSuffix(call.Text(), "Refused.")
	})

	if waitErr != nil || stdout.String() != approvalsRefuseOutput {
		t.Fatalf("the waiting hook = %v, output %q", waitErr, stdout.String())
	}
}

func TestDeskApprovalsEndWithNoDecisionWhenTheTerminalAnswersFirst(t *testing.T) {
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	ask := new(exec.Cmd)
	ask.Path = binDir + "/tgc"
	ask.Args = []string{ask.Path, hookVerb, askWord}
	ask.Env = tgc.Env
	ask.Stdin = strings.NewReader(strings.Replace(approvalsAskPayload, "%s", project, 1))

	var stdout bytes.Buffer

	ask.Stdout = &stdout

	startErr := errors.Join(promptErr, stepErr, ask.Start())
	if startErr != nil {
		t.Fatalf("hooks = %v", startErr)
	}

	defer func() { _ = ask.Process.Kill() }()

	finished := make(chan error, 1)

	go func() { finished <- ask.Wait() }()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == approvalsRequestText &&
			len(call.Buttons()) > 0
	})

	endErr := ask.Process.Signal(syscall.SIGTERM)

	var killed error

	select {
	case killed = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), approvalsRequestText) &&
			strings.HasSuffix(call.Text(), "Answered at the desk.")
	})

	var exit *exec.ExitError

	if endErr != nil || !errors.As(killed, &exit) || exit.ExitCode() != -1 || stdout.Len() != 0 {
		t.Fatalf("end = %v, hook = %v, output of the hook = %q", endErr, killed, stdout.String())
	}
}

func TestDeskApprovalsEndWithNoDecisionWhenTheDesktopAppFinishedTheTool(t *testing.T) {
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	ask := new(exec.Cmd)
	ask.Path = binDir + "/tgc"
	ask.Args = []string{ask.Path, hookVerb, askWord}
	ask.Env = tgc.Env
	ask.Stdin = strings.NewReader(strings.Replace(approvalsAskPayload, "%s", project, 1))

	var stdout bytes.Buffer

	ask.Stdout = &stdout

	startErr := errors.Join(promptErr, stepErr, ask.Start())
	if startErr != nil {
		t.Fatalf("hooks = %v", startErr)
	}

	defer func() { _ = ask.Process.Kill() }()

	finished := make(chan error, 1)

	go func() { finished <- ask.Wait() }()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == approvalsRequestText &&
			len(call.Buttons()) > 0
	})

	endErr := func() error {
		done := new(exec.Cmd)
		done.Path = binDir + "/tgc"
		done.Args = []string{done.Path, hookVerb}
		done.Env = tgc.Env
		done.Stdin = strings.NewReader(strings.Replace(approvalsDonePayload, "%s", project, 1))

		return done.Run()
	}()

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), approvalsRequestText) &&
			strings.HasSuffix(call.Text(), "Answered at the desk.")
	})

	if endErr != nil || waitErr != nil || stdout.Len() != 0 {
		t.Fatalf("end = %v, hook = %v, output of the hook = %q", endErr, waitErr, stdout.String())
	}
}

func TestDeskApprovalsEndWithNoDecisionWhenTgcStops(t *testing.T) {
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	ask := new(exec.Cmd)
	ask.Path = binDir + "/tgc"
	ask.Args = []string{ask.Path, hookVerb, askWord}
	ask.Env = tgc.Env
	ask.Stdin = strings.NewReader(strings.Replace(approvalsAskPayload, "%s", project, 1))

	var stdout bytes.Buffer

	ask.Stdout = &stdout

	startErr := errors.Join(promptErr, stepErr, ask.Start())
	if startErr != nil {
		t.Fatalf("hooks = %v", startErr)
	}

	defer func() { _ = ask.Process.Kill() }()

	finished := make(chan error, 1)

	go func() { finished <- ask.Wait() }()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == approvalsRequestText &&
			len(call.Buttons()) > 0
	})

	endErr := tgc.Process.Signal(syscall.SIGTERM)

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), approvalsRequestText) &&
			strings.HasSuffix(call.Text(), "Not answered: tgc stopped.")
	})

	if endErr != nil || waitErr != nil || stdout.Len() != 0 {
		t.Fatalf("end = %v, hook = %v, output of the hook = %q", endErr, waitErr, stdout.String())
	}
}
