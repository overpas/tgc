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
)

const (
	methodPin           = "pinChatMessage"
	methodDeleteMessage = "deleteMessage"
	startedLine         = "Opus 5.5 · Auto · fix-auth"
)

func TestSessionShowsItsStatusInAPinnedMessageThatLivesThroughARestart(t *testing.T) {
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
		os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		os.WriteFile(
			filepath.Join(project, ".git", "HEAD"), []byte("ref: refs/heads/fix-auth\n"), 0o600,
		),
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

	t.Cleanup(bot.Close)

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path}
	first.Env = env

	err = first.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = first.Process.Kill() })

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	status := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == startedLine
	})
	pin := bot.WaitCall(t, methodPin, func(fakeCall) bool { return true })
	removed := bot.WaitCall(t, methodDeleteMessage, func(fakeCall) bool { return true })

	bot.Say(group, 501, ownerID, "/mode accept edits")

	changed := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Opus 5.5 · Accept edits · fix-auth"
	})

	bot.Say(group, 501, ownerID, "/status")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Opus 5.5 · Accept edits · fix-auth"+noticeClose
	})

	bot.Say(group, 501, ownerID, "hello")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello
	})

	stopErr := first.Process.Signal(os.Interrupt)
	waitErr := first.Wait()

	headErr := os.WriteFile(
		filepath.Join(project, ".git", "HEAD"), []byte("ref: refs/heads/next\n"), 0o600,
	)

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path}
	second.Env = env

	err = errors.Join(stopErr, waitErr, headErr, second.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = second.Process.Kill()
		_ = second.Wait()
	}()

	bot.Say(group, 501, ownerID, "hello again")

	continued := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Opus 5.5 · ") && strings.HasSuffix(call.Text(), "· next")
	})

	sent := 0

	for _, call := range bot.Calls(methodSend) {
		if strings.HasPrefix(call.Text(), "Opus 5.5 · ") {
			sent++
		}
	}

	messageID := pin.Params[keyMessageID]
	silent := []any{status.Params["disable_notification"], pin.Params["disable_notification"]}

	if silent[0] != true || silent[1] != true || removed.Params[keyMessageID] == messageID ||
		changed.Params[keyMessageID] != messageID || continued.Params[keyMessageID] != messageID ||
		sent != 1 || len(bot.Calls(methodPin)) != 1 || len(bot.Calls(methodDeleteMessage)) != 1 {
		t.Fatalf(
			"status = %+v, pin = %+v, line = %+v, edits = %+v and %+v, sent = %d",
			status, pin, removed, changed, continued, sent,
		)
	}
}

func TestDeskSessionShowsItsStatusAndFollowsTheBranch(t *testing.T) {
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
	folder := strings.Map(func(char rune) rune {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
			return char
		}

		return '-'
	}, project)

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		os.WriteFile(
			filepath.Join(project, ".git", "HEAD"), []byte("ref: refs/heads/fix-auth\n"), 0o600,
		),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.MkdirAll(".claude/projects/"+folder, 0o750),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"s1","cwd":"`+project+`","kind":"interactive",`+
				`"name":"Desk status","nameSource":"user","hostSessionId":"local_y",`+
				`"status":"idle"}`), 0o600,
		),
		root.WriteFile(".claude/projects/"+folder+"/s1.jsonl", []byte(
			`{"type":"assistant","effort":"high","message":{"model":"claude-opus-5-6"}}`+"\n"+
				`{"type":"permission-mode","permissionMode":"auto"}`+"\n"), 0o600),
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

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "Opus 5.6 · high · Auto · fix-auth"
	})
	pin := bot.WaitCall(t, methodPin, func(fakeCall) bool { return true })

	err = os.WriteFile(
		filepath.Join(project, ".git", "HEAD"), []byte("ref: refs/heads/next\n"), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	changed := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Opus 5.6 · high · Auto · next"
	})

	if changed.Params[keyMessageID] != pin.Params[keyMessageID] {
		t.Fatalf("edit = %+v, want the pinned message %+v", changed, pin)
	}
}
