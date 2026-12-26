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
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	textEndedCommand = "This session ended. Write a message here to continue it."
	textOpenAtDesk   = "This session is open at the desk. Close it there first, then write here again."
	textRunsInTgc    = "The session continues here, and your message went to it. " +
		"To use it at the desk again, open it there."
	textEndTail = "Or write here to continue it from Telegram."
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
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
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

	if logErr != nil || len(sessionID) != 2 ||
		!strings.HasSuffix(note.Text(), textEndTail+noticeClose) {
		t.Fatalf("note = %q, log = %v, want the end note with the offer:\n%s",
			note.Text(), logErr, logData)
	}

	var resumed claudeEntry

	for line := range strings.SplitSeq(string(logData), "\n") {
		if strings.Contains(line, `"--resume"`) {
			err = json.Unmarshal([]byte(line), &resumed)
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	wantArgs := []string{
		"-p", "--input-format", streamJSON, "--output-format", streamJSON, "--verbose",
		"--permission-prompt-tool", "stdio", "--resume", sessionID[1],
	}

	if !reflect.DeepEqual(resumed.Args, wantArgs) {
		t.Fatalf("claude continued with %q, want %q", resumed.Args, wantArgs)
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
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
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
		return call.Text() == noticeOpen+textOpenAtDesk+noticeClose && call.Thread() == 501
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
			strings.HasPrefix(call.Text(),
				noticeOpen+"The session ended at the desk. This topic will be deleted on ")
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
		return call.Text() == noticeOpen+textRunsInTgc+noticeClose && call.Thread() == deskThreadID
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "You said: continue here" && call.Thread() == deskThreadID
	})

	sequence := bot.Sequence()
	noteAt := slices.IndexFunc(sequence, func(call fakeCall) bool {
		return call.Method == methodSend && call.Text() == noticeOpen+textRunsInTgc+noticeClose
	})
	progressAt := slices.IndexFunc(sequence[noteAt+1:], func(call fakeCall) bool {
		return call.Method == methodSend && call.Thread() == deskThreadID &&
			strings.Contains(call.Text(), " · 0 steps · ")
	})

	logData, logErr := root.ReadFile("claude.log")

	if logErr != nil || progressAt < 0 ||
		!strings.HasSuffix(note.Text(), "Write here to continue it from Telegram."+noticeClose) ||
		!strings.Contains(string(logData), `"--resume","s1"`) {
		t.Fatalf("note = %q, log = %v, restart note at %d, progress at %d, want the desk note with the "+
			"offer, the restart note before the progress and a resume of s1:\n%s",
			note.Text(), logErr, noteAt, progressAt, logData)
	}

	bot.Say(mainChat, 0, ownerID, "/list")

	listing := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 0 && strings.Contains(call.Text(), deskTopicName)
	})

	if strings.Contains(listing.Text(), "· desk ·") {
		t.Fatalf("listing = %q, want no desk mark for a session that runs in tgc", listing.Text())
	}
}
