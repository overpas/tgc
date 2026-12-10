//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	approvalsOffLine = "Desk approvals are off. Run tgc setup to turn them on."
	reportingHooks   = `{"hooks":{` +
		`"UserPromptSubmit":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"PreToolUse":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"MessageDisplay":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"Stop":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"SessionEnd":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"Notification":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}],` +
		`"PermissionRequest":[{"hooks":[{"type":"command","command":"\"%[1]s\" hook"}]}]}}`
)

func TestDeskApprovalsOffWithTheHooksOfDeskSessionsOnlyGiveANoticeAndChangeNothing(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)

	t.Cleanup(func() { _ = os.RemoveAll(home) })

	root, rootErr := os.OpenRoot(home)
	pid := strconv.Itoa(os.Getpid())
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	err := errors.Join(buildErr, homeErr, rootErr, absErr)
	if err == nil {
		err = errors.Join(
			os.MkdirAll(filepath.Join(project, ".git"), 0o750),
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
	}

	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	env := slices.Concat(os.Environ(), []string{"HOME=" + home, appEnvID, appEnvHash})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	byHand := []byte(strings.ReplaceAll(reportingHooks, "%[1]s", binDir+"/tgc"))

	err = root.WriteFile(settingsRel, byHand, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	bot := newFakeBotAPI()

	defer bot.Close()

	outFile, outErr := root.Create("out.txt")
	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})
	tgc.Stdout = outFile

	err = errors.Join(outErr, tgc.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	started := ""

	for range 500 {
		data, _ := root.ReadFile("out.txt")
		started = string(data)

		if strings.Contains(started, approvalsOffLine) {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	_, hookSocketErr := root.Stat(hookSocketPath)

	promptHook := new(exec.Cmd)
	promptHook.Path = binDir + "/tgc"
	promptHook.Args = []string{promptHook.Path, hookVerb}
	promptHook.Env = tgc.Env
	promptHook.Stdin = strings.NewReader(
		`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"` +
			project + `","prompt":"` + deskPromptText + `"}`)

	promptErr := promptHook.Run()
	if promptErr != nil {
		t.Fatalf("prompt hook failed: %v", promptErr)
	}

	bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	})

	stepHook := new(exec.Cmd)
	stepHook.Path = binDir + "/tgc"
	stepHook.Args = []string{stepHook.Path, hookVerb}
	stepHook.Env = tgc.Env
	stepHook.Stdin = strings.NewReader(
		`{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"` +
			project + `","tool_name":"Bash","tool_input":{"command":"go test"}}`)

	stepErr := stepHook.Run()
	if stepErr != nil {
		t.Fatalf("step hook failed: %v", stepErr)
	}

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Working · 1 step")
	})

	askHook := new(exec.Cmd)
	askHook.Path = binDir + "/tgc"
	askHook.Args = []string{askHook.Path, hookVerb}
	askHook.Env = tgc.Env
	askHook.Stdin = strings.NewReader(
		`{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"` +
			project + `","tool_name":"Bash","tool_input":{"command":"go test"}}`)

	askErr := askHook.Run()
	if askErr != nil {
		t.Fatalf("ask hook failed: %v", askErr)
	}

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Waits for you at the desk")
	})

	after, afterErr := root.ReadFile(settingsRel)

	if statusErr != nil || !strings.Contains(string(statusOutput), approvalsOffLine) ||
		strings.Contains(string(statusOutput), deskOffLine) ||
		!strings.Contains(started, approvalsOffLine) || strings.Contains(started, deskOffLine) ||
		hookSocketErr != nil || afterErr != nil || string(after) != string(byHand) {
		t.Fatalf(
			"status = %q, %v\nstart = %q\nhook socket = %v\nsettings = %q, %v",
			statusOutput, statusErr, started, hookSocketErr, after, afterErr,
		)
	}
}
