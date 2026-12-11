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

func TestEffortCommandChangesTheEffortOfTheModelAndSaysWhenThereIsNone(t *testing.T) {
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

	bot.Say(group, 501, ownerID, "/effort")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "Effort: default"
	})

	wantButtons := [][]fakeButton{
		{
			{Text: "low", Data: picker.Buttons()[0][0].Data},
			{Text: "medium", Data: picker.Buttons()[0][1].Data},
			{Text: "high", Data: picker.Buttons()[0][2].Data},
		},
		{
			{Text: "xhigh", Data: picker.Buttons()[1][0].Data},
			{Text: "max", Data: picker.Buttons()[1][1].Data},
		},
	}

	bot.Tap(group, 501, ownerID, 1, picker.Buttons()[0][2].Data)

	changed := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "Effort: high."
	})

	bot.Say(group, 501, ownerID, "/effort MAX")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Effort: max."+noticeClose
	})

	bot.Say(group, 501, ownerID, "/effort")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Effort: max") && len(call.Buttons()) > 0 &&
			call.Buttons()[1][1].Text == "✓ max"
	})

	bot.Say(group, 501, ownerID, "/model haiku")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Model: Haiku 5.5."+noticeClose
	})

	bot.Say(group, 501, ownerID, "/effort")

	none := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Haiku 5.5 has no effort setting."+noticeClose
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

	var efforts []string

	for _, entry := range entries {
		if entry.Subtype == "apply_flag_settings" {
			efforts = append(efforts, entry.Effort)
		}
	}

	if !reflect.DeepEqual(picker.Buttons(), wantButtons) || len(changed.Buttons()) != 0 ||
		len(none.Buttons()) != 0 || !reflect.DeepEqual(efforts, []string{"high", "max"}) {
		t.Fatalf("buttons = %v, efforts = %v, want five levels and two changes",
			picker.Buttons(), efforts)
	}
}
