//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProgressEndsDoneAfterTheFinalAnswer(t *testing.T) {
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

	bot.Say(group, 501, ownerID, "use tools")

	first := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && strings.Contains(call.Text(), "Working")
	})

	firstID := 100

	for _, call := range bot.Calls(methodSend) {
		firstID++

		if call.Text() == first.Text() {
			break
		}
	}

	answer := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "Built it"
	})

	done := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Done · 2 steps")
	})

	answerAt, doneAt := -1, -1

	for index, call := range bot.Sequence() {
		switch {
		case call.Method == methodSend && call.Text() == "Built it":
			answerAt = index
		case call.Method == methodEdit && strings.Contains(call.Text(), "Done · 2 steps"):
			doneAt = index
		}
	}

	_, silent := answer.Params["disable_notification"]

	if silent || answer.Params["parse_mode"] != modeHTML || answerAt < 0 || answerAt > doneAt {
		t.Fatalf("answer at %d (silent %v), done at %d, want an alerting answer, then Done",
			answerAt, silent, doneAt)
	}

	if done.Params[keyMessageID] != float64(firstID) ||
		!strings.Contains(done.Text(), "<blockquote expandable><code>Read main.go</code>") {
		t.Fatalf("done = %q, want the steps folded in the progress message %d", done.Text(), firstID)
	}
}
