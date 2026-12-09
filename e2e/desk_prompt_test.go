//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"encoding/json"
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

func TestDeskPromptFromThePhoneRunsInTheSessionWithoutASecondPost(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"))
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

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"TGC_STANDIN_CLAUDE=" + binDir + "/claude", "FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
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
	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})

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

	answer := new(exec.Cmd)
	answer.Path = binDir + "/tgc"
	answer.Args = []string{answer.Path, hookVerb}
	answer.Env = tgc.Env
	answer.Stdin = strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1","cwd":"` +
		project + `","last_assistant_message":"Fixed."}`)

	hookErr := prompt.Run()

	bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	})

	hookErr = errors.Join(hookErr, answer.Run())

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == "Fixed."
	})

	mod := modSocket{path: filepath.Join(home, promptSocketPath)}
	takes := make(chan modPrompt, 1)

	go func() {
		got, _ := mod.next(t.Context(), "s1")

		takes <- got
	}()

	group := bot.Calls("createForumTopic")[0].Chat()

	var got modPrompt

	for range 100 {
		bot.SayWithID(group, deskThreadID, ownerID, phoneMessageID, phonePromptText)

		select {
		case got = <-takes:
		case <-time.After(2 * time.Second):
			continue
		}

		break
	}

	submitted := new(exec.Cmd)
	submitted.Path = binDir + "/tgc"
	submitted.Args = []string{submitted.Path, hookVerb}
	submitted.Env = tgc.Env
	submitted.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s1",` +
		`"cwd":"` + project + `","prompt":"` + phonePromptText + `"}`)

	reportErr := mod.report(t.Context(), "s1", got.ID, true)

	hookErr = errors.Join(hookErr, submitted.Run())

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"make"}}`)

	hookErr = errors.Join(hookErr, step.Run())

	finish := new(exec.Cmd)
	finish.Path = binDir + "/tgc"
	finish.Args = []string{finish.Path, hookVerb}
	finish.Env = tgc.Env
	finish.Stdin = strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1","cwd":"` +
		project + `","last_assistant_message":"Shipped."}`)

	hookErr = errors.Join(hookErr, finish.Run())

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == "Shipped."
	})
	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Done · 1 step")
	})

	data, readErr := root.ReadFile(accountPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	noteSent := false

	for _, call := range bot.Calls(methodSend) {
		noteSent = noteSent || call.Text() == "Waits: Claude finishes the current turn first."
	}

	if errors.Join(hookErr, reportErr, readErr, jsonErr) != nil || got.Text != phonePromptText ||
		len(doc.Posts) != 1 || doc.Posts[0].Text != deskPromptText || noteSent {
		t.Fatalf(
			"errors = %v %v %v %v, taken = %+v, posts = %+v, note = %v",
			hookErr, reportErr, readErr, jsonErr, got, doc.Posts, noteSent,
		)
	}
}
