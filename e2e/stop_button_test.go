//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStopButtonEndsTheTurnAndDropsTheWaitingMessages(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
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
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	bot := newFakeBotAPI()
	defer bot.Close()

	outFile, err := root.Create("out.txt")
	if err != nil {
		t.Fatal(err)
	}

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	tgc.Stdout = outFile

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "work until stopped")

	progress := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Working") && len(call.Buttons()) > 0
	})

	bot.SayWithID(group, 501, ownerID, 31, "queued one")

	bot.WaitReaction(t, 31, reactionEyes)

	bot.Tap(group, 501, ownerID, 1, progress.Buttons()[0][0].Data)

	stopped := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Stopped") && strings.Contains(call.Text(), "Read")
	})

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Stopped. 1 waiting message was not sent."+noticeClose
	})

	bot.WaitReaction(t, 31, reactionClear)

	bot.Say(group, 501, ownerID, "hello")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "You said: hello"
	})

	bot.Tap(group, 501, ownerID, 1, progress.Buttons()[0][0].Data)

	bot.WaitCall(t, "answerCallbackQuery", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "already ended")
	})

	bot.Say(group, 501, ownerID, "/stop")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Nothing runs in this session."+noticeClose
	})

	data, err := root.ReadFile("claude.log")
	if err != nil {
		t.Fatal(err)
	}

	var entries []claudeEntry

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var entry claudeEntry

		err = json.Unmarshal([]byte(line), &entry)
		if err != nil {
			t.Fatal(err)
		}

		entries = append(entries, entry)
	}

	interrupts := 0
	queued := 0

	for _, entry := range entries {
		if entry.Subtype == "interrupt" {
			interrupts++
		}

		if entry.Text == "queued one" {
			queued++
		}
	}

	for _, call := range bot.Calls(methodSend) {
		if strings.HasPrefix(call.Text(), noticeOpen+"Error") {
			t.Fatalf("sent %q, want no error text for a stop", call.Text())
		}
	}

	wantButtons := [][]fakeButton{{{Text: "Stop", Data: progress.Buttons()[0][0].Data}}}

	if !reflect.DeepEqual(progress.Buttons(), wantButtons) || len(stopped.Buttons()) != 0 ||
		interrupts != 1 || queued != 0 {
		t.Fatalf("buttons = %v, stopped buttons %v, interrupts %d, queued %d, want one interrupt",
			progress.Buttons(), stopped.Buttons(), interrupts, queued)
	}
}
