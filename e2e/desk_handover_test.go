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

const textContinuesAt = noticeOpen + "This session continues at the desk." + noticeClose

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
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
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
