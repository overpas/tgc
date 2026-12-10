//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	textEndedCommand = "This session ended. Write a message here to continue it."
	textOpenAtDesk   = "This session is open at the desk. Close it there first, then write here again."
	textRunsInTgc    = "This session now runs in tgc. To continue at the desk, open it there again."
	textContinuesAt  = "This session continues at the desk."
	textEndTail      = "Or write here to continue it from Telegram."
)

func TestRestartStartsTheSessionAgainFromAMessageInItsClosedTopic(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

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
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	bot.Say(group, 501, ownerID, "/close")

	note := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "claude --resume") && call.Thread() == 501
	})

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })

	bot.Say(group, 501, ownerID, "back again")

	bot.WaitCall(t, "reopenForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textBack && call.Thread() == 501
	})

	sessionID := regexp.MustCompile(`--resume ([0-9a-f-]{36})`).FindStringSubmatch(note.Text())
	logData, logErr := root.ReadFile("claude.log")

	if logErr != nil || len(sessionID) != 2 || !strings.HasSuffix(note.Text(), textEndTail) ||
		!strings.Contains(string(logData), `"--resume","`+sessionID[1]+`"`) {
		t.Fatalf("note = %q, log = %v, want the end note with the offer and a resume of the session:\n%s",
			note.Text(), logErr, logData)
	}

	bot.Say(mainChat, 0, ownerID, "/list")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 0 && strings.Contains(call.Text(), "hello") &&
			!strings.Contains(call.Text(), "Ended")
	})
}

func TestRestartIsRefusedForAClosedTopicOfASessionOpenAtTheDesk(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
		root.MkdirAll(".claude/sessions", 0o750),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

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
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	bot.Say(group, 501, ownerID, "/close")

	note := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "claude --resume") && call.Thread() == 501
	})

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })

	sessionID := regexp.MustCompile(`--resume ([0-9a-f-]{36})`).FindStringSubmatch(note.Text())
	if len(sessionID) != 2 {
		t.Fatalf("note = %q, want the id of the session", note.Text())
	}

	pid := strconv.Itoa(os.Getpid())

	err = root.WriteFile(
		".claude/sessions/"+pid+".json",
		[]byte(`{"pid":`+pid+`,"sessionId":"`+sessionID[1]+`","cwd":"`+project+
			`","kind":"interactive"}`), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	bot.Say(group, 501, ownerID, "back again")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textOpenAtDesk && call.Thread() == 501
	})

	logData, logErr := root.ReadFile("claude.log")

	if logErr != nil || strings.Contains(string(logData), `"--resume"`) ||
		len(bot.Calls("reopenForumTopic")) != 0 {
		t.Fatalf("log = %v, reopens = %d, want no process and no reopen:\n%s",
			logErr, len(bot.Calls("reopenForumTopic")), logData)
	}
}

func TestRestartStartsAnEndedDeskSessionUnderTgc(t *testing.T) {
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
		root.WriteFile("served-s1", nil, 0o600),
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
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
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

	group := bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	}).Chat()

	end := new(exec.Cmd)
	end.Path = binDir + "/tgc"
	end.Args = []string{end.Path, hookVerb}
	end.Env = tgc.Env
	end.Stdin = strings.NewReader(`{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"` +
		project + `","reason":"other"}`)

	endErr := end.Run()

	note := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID &&
			strings.HasPrefix(call.Text(), "The session ended at the desk. This topic will be deleted on ")
	})
	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool {
		return call.Thread() == deskThreadID
	})

	err = errors.Join(promptErr, endErr, root.Remove(".claude/sessions/"+pid+".json"))
	if err != nil {
		t.Fatal(err)
	}

	bot.Say(group, deskThreadID, ownerID, "continue here")

	bot.WaitCall(t, "reopenForumTopic", func(call fakeCall) bool {
		return call.Thread() == deskThreadID
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textRunsInTgc && call.Thread() == deskThreadID
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "You said: continue here" && call.Thread() == deskThreadID
	})

	logData, logErr := root.ReadFile("claude.log")

	if logErr != nil || !strings.HasSuffix(note.Text(), "Write here to continue it from Telegram.") ||
		!strings.Contains(string(logData), `"--resume","s1"`) {
		t.Fatalf("note = %q, log = %v, want the desk note with the offer and a resume of s1:\n%s",
			note.Text(), logErr, logData)
	}

	bot.Say(mainChat, 0, ownerID, "/list")

	listing := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 0 && strings.Contains(call.Text(), deskTopicName)
	})

	if strings.Contains(listing.Text(), "· desk ·") {
		t.Fatalf("listing = %q, want no desk mark for a session that runs in tgc", listing.Text())
	}
}

func TestDeskSessionWithTheIdOfASessionOfTgcTakesItOver(t *testing.T) {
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

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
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
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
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

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true })
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/")
	})

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	logData, logErr := root.ReadFile("claude.log")
	started := regexp.MustCompile(`"--session-id","([0-9a-f-]{36})"`)
	sessionID := started.FindStringSubmatch(string(logData))

	if logErr != nil || len(sessionID) != 2 {
		t.Fatalf("log = %v, want the id of the started session:\n%s", logErr, logData)
	}

	pid := strconv.Itoa(os.Getpid())

	err = root.WriteFile(
		".claude/sessions/"+pid+".json",
		[]byte(`{"pid":`+pid+`,"sessionId":"`+sessionID[1]+`","cwd":"`+project+`","kind":"interactive",`+
			`"entrypoint":"claude-desktop","name":"Own work","nameSource":"user",`+
			`"hostSessionId":"local_y"}`), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	deskPrompt := new(exec.Cmd)
	deskPrompt.Path = binDir + "/tgc"
	deskPrompt.Args = []string{deskPrompt.Path, hookVerb}
	deskPrompt.Env = tgc.Env
	deskPrompt.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"` +
		sessionID[1] + `","cwd":"` + project + `","prompt":"` + deskPromptText + `"}`)

	promptErr := deskPrompt.Run()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textContinuesAt && call.Thread() == 501
	})

	for range 500 {
		data, _ := root.ReadFile(accountPath)

		if strings.Contains(string(data), deskPromptText) {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	data, readErr := root.ReadFile(accountPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	bot.Say(mainChat, 0, ownerID, "/list")

	listing := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 0 && strings.Contains(call.Text(), "· desk ·")
	})

	stopped := false

	for range 500 {
		data, _ := root.ReadFile("claude.log")

		stopped = strings.Contains(string(data), `"event":"eof"`)
		if stopped {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	got := []any{
		errors.Join(promptErr, readErr, jsonErr), len(doc.Posts), stopped,
		len(bot.Calls("closeForumTopic")),
	}

	if want := []any{nil, 1, true, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: one prompt post, a stopped process and an open topic; "+
			"posts %+v, listing %q", got, want, doc.Posts, listing.Text())
	}

	if post := doc.Posts[0]; post.Text != deskPromptText || post.ThreadID != 501 {
		t.Fatalf("post = %+v, want the desk prompt in the topic", post)
	}
}
