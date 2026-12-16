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

func TestProgressMessageShowsStepsAndNote(t *testing.T) {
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

	_, silent := first.Params["disable_notification"]

	step := bot.WaitSendOrEdit(t, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Working · 1 step")
	})

	firstID := 100

	for _, call := range bot.Calls(methodSend) {
		firstID++

		if call.Text() == first.Text() {
			break
		}
	}

	change := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "Working · 2 steps")
	})

	if !silent || first.Params["parse_mode"] != modeHTML ||
		!strings.Contains(step.Text(), "<b>Working · 1 step · 0:0") ||
		!strings.Contains(step.Text(), "<code>Read main.go</code>") {
		t.Fatalf("first progress call = %q, step call = %q, want a silent message, then the first step",
			first.Text(), step.Text())
	}

	if change.Params[keyMessageID] != float64(firstID) ||
		!strings.Contains(change.Text(), "<blockquote>Now building the project</blockquote>") ||
		!strings.Contains(change.Text(), "<code>Bash go build ./... &amp;&amp; echo &lt;ok&gt;</code>") ||
		strings.Contains(change.Text(), "Grep") {
		t.Fatalf("change = %q, want the steps and the note on message %d", change.Text(), firstID)
	}
}
