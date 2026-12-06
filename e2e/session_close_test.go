//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCloseAndStopEndEachOpenSession(t *testing.T) {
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

	list := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/")
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: ") &&
			strings.HasSuffix(call.Text(), "/502")
	})

	bot.Say(group, 501, ownerID, "/close")

	note := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "claude --resume") && call.Thread() == 501
	})

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })

	bot.Say(group, 501, ownerID, "hello again")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "not running") && strings.Contains(call.Text(), "/new")
	})

	err = tgc.Process.Signal(os.Interrupt)
	waitErr := tgc.Wait()

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "claude --resume") && call.Thread() == 502
	})
	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 502 })

	sessionID := regexp.MustCompile(`--resume ([0-9a-f-]{36})`).FindStringSubmatch(note.Text())
	logData, logErr := root.ReadFile("claude.log")
	output, outErr := root.ReadFile("out.txt")

	err = errors.Join(err, logErr, outErr)
	if err != nil || len(sessionID) != 2 || !strings.Contains(string(logData), sessionID[1]) {
		t.Fatalf("note = %q, %v, want the id of a session that claude started", note.Text(), err)
	}

	if !strings.Contains(note.Text(), "cd '"+project+"'") || waitErr != nil ||
		!strings.Contains(string(output), "tgc runs.") ||
		!strings.Contains(string(output), "Main chat: https://t.me/tgc_") ||
		!strings.Contains(string(output), "tgc stopped.") || len(bot.Calls("closeForumTopic")) != 2 {
		t.Fatalf("tgc ended with %v after %d closes:\n%s",
			waitErr, len(bot.Calls("closeForumTopic")), output)
	}
}
