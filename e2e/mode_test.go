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

func TestModeCommandChangesTheModeByTapOrByName(t *testing.T) {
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

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 &&
			strings.HasSuffix(call.Text(), "Mode: Auto · Model: Opus 5.5"+noticeClose)
	})

	bot.Say(group, 501, ownerID, "/mode")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Mode: Auto\n")
	})

	wantText := "Mode: Auto\nDefault: asks before edits and commands\n" +
		"Accept edits: edits files with no question\nPlan: plans first and asks for approval\n" +
		"Auto: decides by itself"
	wantButtons := [][]fakeButton{
		{
			{Text: "Default", Data: picker.Buttons()[0][0].Data},
			{Text: "Accept edits", Data: picker.Buttons()[0][1].Data},
		},
		{
			{Text: "Plan", Data: picker.Buttons()[1][0].Data},
			{Text: "✓ Auto", Data: picker.Buttons()[1][1].Data},
		},
	}

	bot.Tap(group, 501, ownerID, 1, picker.Buttons()[1][0].Data)

	changed := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == textModePlan
	})

	bot.Say(group, 501, ownerID, "/mode ACCEPT edits")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Mode: Accept edits."+noticeClose
	})

	bot.Say(group, 501, ownerID, "/mode nonsense")

	second := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Mode: Accept edits\n") && len(call.Buttons()) > 0
	})

	bot.Say(group, 501, ownerID, "/close")

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool { return call.Thread() == 501 })

	bot.Tap(group, 501, ownerID, 1, second.Buttons()[0][0].Data)

	gone := bot.WaitCall(t, "answerCallbackQuery", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "not running")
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

	var modes []string

	for _, entry := range entries {
		if entry.Subtype == "set_permission_mode" {
			modes = append(modes, entry.Mode)
		}
	}

	if picker.Text() != wantText || !reflect.DeepEqual(picker.Buttons(), wantButtons) ||
		len(changed.Buttons()) != 0 || !reflect.DeepEqual(modes, []string{"plan", "acceptEdits"}) ||
		gone.Text() != "The session is not running." {
		t.Fatalf("picker = %q with %v, modes = %v, want the four modes and two changes",
			picker.Text(), picker.Buttons(), modes)
	}
}
