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
	questionAskPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"%s",` +
		`"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which?",` +
		`"header":"Pick","multiSelect":false,"options":[{"label":"A","description":"first"},` +
		`{"label":"B","description":"second"}]}]}}`
	questionDonePayload = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"%s",` +
		`"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which?",` +
		`"header":"Pick","multiSelect":false,"options":[{"label":"A","description":"first"},` +
		`{"label":"B","description":"second"}]}],"answers":{"Which?":"B"}},"tool_response":{}}`
	questionAllowOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"allow","updatedInput":{"answers":{"Which?":"A"},` +
		`"questions":[{"header":"Pick","multiSelect":false,"options":[` +
		`{"description":"first","label":"A"},{"description":"second","label":"B"}],` +
		`"question":"Which?"}]}}}}`
	planAskPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"%s",` +
		`"tool_name":"ExitPlanMode","tool_input":{"plan":"Do it","planFilePath":"/p.md"}}`
	planDonePayload = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"%s",` +
		`"permission_mode":"default","tool_name":"ExitPlanMode","tool_input":{},` +
		`"tool_response":{"plan":"Do it","isAgent":false,"filePath":"/p.md"}}`
	planAllowOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"allow","updatedInput":{"plan":"Do it","planFilePath":"/p.md"}}}}`
	planFrame = `The user doesn't want to proceed with this tool use. The tool use was ` +
		`rejected (eg. if it was a file edit, the new_string was NOT written to the file). ` +
		`To tell you how to proceed, the user said:\n`
	planKeepOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"deny","message":"` + planFrame +
		`The owner wants to change the plan and will write the change.","interrupt":true}}}`
	planChangeOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"deny","message":"` + planFrame + `Use Go."}}}`
	questionMatch = "Claude asks"
	planMatch     = "Do it"
)

func TestDeskQuestionAnsweredFromThePhoneGivesTheAnswersToClaudeCode(t *testing.T) {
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
	ask.Stdin = strings.NewReader(strings.Replace(questionAskPayload, "%s", project, 1))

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
		return call.Thread() == deskThreadID && len(call.Buttons()) > 0 &&
			strings.HasPrefix(call.Text(), questionMatch)
	})

	bot.Tap(group, deskThreadID, ownerID, 1, request.ButtonData("A"))

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Claude asked\n\nPick: A"
	})

	if waitErr != nil || stdout.String() != questionAllowOutput {
		t.Fatalf("the waiting hook = %v, output %q", waitErr, stdout.String())
	}
}

func TestDeskPlanApprovedFromThePhoneGivesTheInputToClaudeCodeAndShowsTheMode(t *testing.T) {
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
	ask.Stdin = strings.NewReader(strings.Replace(planAskPayload, "%s", project, 1))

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
		return call.Thread() == deskThreadID && len(call.Buttons()) > 0 &&
			strings.Contains(call.Text(), planMatch)
	})

	bot.Tap(group, deskThreadID, ownerID, 1, request.Buttons()[0][0].Data)

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	done := new(exec.Cmd)
	done.Path = binDir + "/tgc"
	done.Args = []string{done.Path, hookVerb}
	done.Env = tgc.Env
	done.Stdin = strings.NewReader(strings.Replace(planDonePayload, "%s", project, 1))

	doneErr := done.Run()

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasSuffix(call.Text(), "Approved. Mode: Default.")
	})

	if waitErr != nil || doneErr != nil || stdout.String() != planAllowOutput {
		t.Fatalf("the waiting hook = %v, %v, output %q", waitErr, doneErr, stdout.String())
	}
}

func TestDeskPlanKeepPlanningFromThePhoneStopsTheTurn(t *testing.T) {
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
	ask.Stdin = strings.NewReader(strings.Replace(planAskPayload, "%s", project, 1))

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
		return call.Thread() == deskThreadID && len(call.Buttons()) > 0 &&
			strings.Contains(call.Text(), planMatch)
	})

	bot.Tap(group, deskThreadID, ownerID, 1, request.Buttons()[0][1].Data)

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasSuffix(call.Text(), "Not approved. Write what to change.")
	})

	if waitErr != nil || stdout.String() != planKeepOutput {
		t.Fatalf("the waiting hook = %v, output %q", waitErr, stdout.String())
	}
}

func TestDeskPlanChangedByATextMessageGivesTheChangeToClaudeCode(t *testing.T) {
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
	ask.Stdin = strings.NewReader(strings.Replace(planAskPayload, "%s", project, 1))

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
		return call.Thread() == deskThreadID && len(call.Buttons()) > 0 &&
			strings.Contains(call.Text(), planMatch)
	})

	bot.Say(group, deskThreadID, ownerID, "Use Go.")

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasSuffix(call.Text(), "Not approved.")
	})

	if waitErr != nil || stdout.String() != planChangeOutput || request.Text() == "" {
		t.Fatalf("the waiting hook = %v, output %q", waitErr, stdout.String())
	}
}

func TestDeskQuestionAnsweredAtTheDeskFirstShowsTheAnswersAndEndsTheHookWithNoOutput(t *testing.T) {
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
	ask.Stdin = strings.NewReader(strings.Replace(questionAskPayload, "%s", project, 1))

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
		return call.Thread() == deskThreadID && len(call.Buttons()) > 0 &&
			strings.HasPrefix(call.Text(), questionMatch)
	})

	done := new(exec.Cmd)
	done.Path = binDir + "/tgc"
	done.Args = []string{done.Path, hookVerb}
	done.Env = tgc.Env
	done.Stdin = strings.NewReader(strings.Replace(questionDonePayload, "%s", project, 1))

	doneErr := done.Run()

	var waitErr error

	select {
	case waitErr = <-finished:
	case <-time.After(approvalsExitWait):
		t.Fatal("the waiting hook did not end")
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasSuffix(call.Text(), "Pick: B\n\nAnswered at the desk.")
	})

	if doneErr != nil || waitErr != nil || stdout.Len() != 0 || request.Text() == "" {
		t.Fatalf("end = %v, hook = %v, output of the hook = %q", doneErr, waitErr, stdout.String())
	}
}
