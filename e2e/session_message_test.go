//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMessageReachesClaudeAndAnswerReturnsToTopic(t *testing.T) {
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

	first := "hello there, this is a rather long first message that goes on"

	bot.Say(group, 501, ownerID, first)
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return call.Text() == "You said: "+first && call.Thread() == 501
	})

	rename := bot.WaitCall(t, "editForumTopic", func(fakeCall) bool { return true })

	bot.Say(group, 501, ownerID, "")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return call.Text() == "Only text reaches the session."
	})

	bot.Say(group, 501, ownerID, "slow one")
	bot.Say(group, 501, ownerID, "second one")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return call.Text() == "You said: second one"
	})

	bot.Say(group, 501, ownerID, "fail turn")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return call.Text() == "Error: Boom"
	})

	data, err := root.ReadFile("claude.log")
	if err != nil {
		t.Fatal(err)
	}

	entries := claudeLog(data).Entries()
	wantKinds := []string{
		"args", "in:initialize", "in:user:" + first, "out:result:You said: " + first,
		"in:user:slow one", "out:result:You said: slow one",
		"in:user:second one", "out:result:You said: second one",
		"in:user:fail turn", "out:result:Boom",
	}

	if !reflect.DeepEqual(claudeLog(data).Kinds(), wantKinds) {
		t.Fatalf("log = %v, want %v", claudeLog(data).Kinds(), wantKinds)
	}

	wantArgs := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--permission-prompt-tool", "stdio", "--session-id", entries[0].Args[len(entries[0].Args)-1],
	}

	resolved, _ := filepath.EvalSymlinks(entries[0].Cwd)
	wantFolder, _ := filepath.EvalSymlinks(project)

	if !reflect.DeepEqual(entries[0].Args, wantArgs) || resolved != wantFolder ||
		rename.Params["name"] != first[:40] {
		t.Fatalf("claude ran with %v in %q, topic named %v",
			entries[0].Args, resolved, rename.Params["name"])
	}
}
