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

const (
	idleDeskName = "Idle desk"
	followedLine = noticeOpen + "Followed from now. The earlier work is at the desk." + noticeClose
	listWait     = 6 * time.Second
)

func TestDeskSessionThatRunsAtStartGetsItsTopicWithTheFollowedNoteAndKeepsIt(t *testing.T) {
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
	startCommand := new(exec.Cmd)
	startCommand.Path = "/bin/ps"
	startCommand.Args = []string{"ps", "-o", "lstart=", "-p", pid}

	startCommand.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	lstart, startErr := startCommand.Output()
	procStart := strings.TrimSpace(string(lstart))
	otherPID := strconv.Itoa(os.Getppid())
	folder := strings.Map(func(char rune) rune {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
			return char
		}

		return '-'
	}, project)

	err = errors.Join(
		rootErr, startErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.MkdirAll(".claude/projects/"+folder, 0o750),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"s1","cwd":"`+project+`","kind":"interactive",`+
				`"entrypoint":"claude-desktop","name":"`+idleDeskName+`","nameSource":"user",`+
				`"hostSessionId":"local_y","status":"idle","procStart":"`+procStart+`"}`), 0o600,
		),
		root.WriteFile(".claude/projects/"+folder+"/s1.jsonl", []byte("{}\n"), 0o600),
		root.WriteFile(
			".claude/sessions/"+otherPID+".json",
			[]byte(`{"pid":`+otherPID+`,"sessionId":"s2","cwd":"`+project+`","kind":"interactive",`+
				`"entrypoint":"claude-desktop","name":"No conversation","nameSource":"user",`+
				`"hostSessionId":"local_z","status":"idle"}`), 0o600,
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

	bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == idleDeskName
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == followedLine
	})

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

	step := new(exec.Cmd)
	step.Path = binDir + "/tgc"
	step.Args = []string{step.Path, hookVerb}
	step.Env = tgc.Env
	step.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s1",` +
		`"cwd":"` + project + `","tool_name":"Bash","tool_input":{"command":"go test"}}`)

	stepErr := step.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && strings.Contains(call.Text(), "Working · 1 step")
	})

	data, readErr := root.ReadFile(accountPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	hookErr := errors.Join(promptErr, stepErr, readErr, jsonErr)

	if hookErr != nil || len(doc.Posts) != 1 || doc.Posts[0].Text != deskPromptText ||
		doc.Posts[0].ThreadID != deskThreadID || len(bot.Calls("createForumTopic")) != 1 {
		t.Fatalf(
			"hooks = %v, posts = %+v, topics = %d",
			hookErr, doc.Posts, len(bot.Calls("createForumTopic")),
		)
	}
}

func TestDeskSessionThatRunsAtStartGetsNoTopicWhenTheHooksAreMissing(t *testing.T) {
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
	startCommand := new(exec.Cmd)
	startCommand.Path = "/bin/ps"
	startCommand.Args = []string{"ps", "-o", "lstart=", "-p", pid}

	startCommand.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	lstart, startErr := startCommand.Output()
	procStart := strings.TrimSpace(string(lstart))
	folder := strings.Map(func(char rune) rune {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
			return char
		}

		return '-'
	}, project)

	err = errors.Join(
		rootErr, startErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.MkdirAll(".claude/projects/"+folder, 0o750),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"s1","cwd":"`+project+`","kind":"interactive",`+
				`"entrypoint":"claude-desktop","name":"`+idleDeskName+`","nameSource":"user",`+
				`"hostSessionId":"local_y","status":"idle","procStart":"`+procStart+`"}`), 0o600,
		),
		root.WriteFile(".claude/projects/"+folder+"/s1.jsonl", []byte("{}\n"), 0o600),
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

	err = errors.Join(setupErr, root.WriteFile(settingsRel, []byte(`{"theme":"dark"}`), 0o600))
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	bot := newFakeBotAPI()

	defer bot.Close()

	outFile, outErr := root.Create("out.txt")
	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = slices.Concat(
		os.Environ(), []string{"HOME=" + home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API=" + bot.URL()},
	)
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

		if strings.Contains(started, deskOffLine) {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	bot.WaitCall(t, "setMyCommands", func(fakeCall) bool { return true })

	time.Sleep(listWait)

	if !strings.Contains(started, deskOffLine) || len(bot.Calls("createForumTopic")) != 0 {
		t.Fatalf(
			"start = %q, topics = %d, want the notice and no topic",
			started, len(bot.Calls("createForumTopic")),
		)
	}
}
