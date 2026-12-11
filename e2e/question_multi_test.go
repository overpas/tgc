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

const markedApple = "✓ Apple"

func TestTwoQuestionsAreAnsweredWithMarksAndDone(t *testing.T) {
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

	bot.Say(group, 501, ownerID, "ask two questions")

	first := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Claude asks · 1 of 2")
	})

	bot.Tap(group, 501, ownerID, 1, first.Buttons()[0][0].Data)

	second := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Claude asks · 2 of 2\n\nColor: Red\n\nFruit")
	})

	done := second.Buttons()[3][0].Data

	bot.Tap(group, 501, ownerID, 1, done)

	empty := bot.WaitCall(t, "answerCallbackQuery", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Mark at least one option")
	})

	bot.Tap(group, 501, ownerID, 1, second.Buttons()[0][0].Data)

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		buttons := call.Buttons()

		return len(buttons) == 4 && buttons[0][0].Text == markedApple && buttons[1][0].Text == "Plum"
	})

	bot.Tap(group, 501, ownerID, 1, second.Buttons()[1][0].Data)

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		buttons := call.Buttons()

		return len(buttons) == 4 && buttons[0][0].Text == markedApple && buttons[1][0].Text == "✓ Plum"
	})

	bot.Tap(group, 501, ownerID, 1, done)

	final := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Claude asked\n\nColor: Red\nFruit: Apple, Plum"
	})

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == `Answers {"Which color?":"Red","Which fruits?":"Apple, Plum"}`
	})

	if empty.Text() != "Mark at least one option first." || len(final.Buttons()) != 0 {
		t.Fatalf("notice = %q, final buttons %v, want a notice and no buttons",
			empty.Text(), final.Buttons())
	}
}
