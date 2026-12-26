//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAssistantStartsASessionWithATaskAndStopsItByFreeText(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "start a session and fix the login test")

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat &&
			strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == group && call.Thread() == 501 &&
			strings.Contains(call.Text(), "You said: fix the login test")
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && strings.Contains(call.Text(), "The task went to it.")
	})

	bot.Say(mainChat, 0, ownerID, "stop the session")

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && strings.Contains(call.Text(), "Stopped the session")
	})
}

func TestModelCommandInTheMainChatChangesTheModelOfTheSameAssistant(t *testing.T) {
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

	err = errors.Join(
		err,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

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

	bot.Say(mainChat, 0, ownerID, "/model")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Model: Haiku 5.5\n")
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][2].Data)

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Model: Sonnet 5.5."
	})

	bot.Say(mainChat, 0, ownerID, "which sessions wait")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && strings.Contains(call.Text(), "You said: which sessions wait")
	})

	data, err := root.ReadFile("claude.log")
	if err != nil {
		t.Fatal(err)
	}

	var events []string

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var entry claudeEntry

		err = json.Unmarshal([]byte(line), &entry)
		if err != nil {
			t.Fatal(err)
		}

		switch {
		case entry.Event == "args":
			events = append(events, "process")
		case entry.Subtype == "set_model":
			events = append(events, entry.Model)
		case entry.Type == "user":
			events = append(events, entry.Text)
		}
	}

	if !slices.Equal(events, []string{"process", "sonnet", "which sessions wait"}) {
		t.Fatalf("events = %v, want one process that changes its model and then answers", events)
	}
}
