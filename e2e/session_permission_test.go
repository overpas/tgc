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

func TestPermissionButtonsReachClaude(t *testing.T) {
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
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "run bash")

	request := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return len(call.Buttons()) > 0 && strings.Contains(call.Text(), "touch /tmp/fakeclaude-file-1")
	})

	wantButtons := [][]fakeButton{{
		{Text: "Allow", Data: request.Buttons()[0][0].Data},
		{Text: "Refuse", Data: request.Buttons()[0][1].Data},
	}}

	bot.Tap(group, 501, ownerID, 1, request.Buttons()[0][0].Data)

	edit := bot.WaitCall(t, "editMessageText", func(call fakeCall) bool {
		return strings.HasSuffix(call.Text(), "Allowed.")
	})

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Permission allow")
	})

	bot.Tap(group, 501, ownerID, 1, request.Buttons()[0][0].Data)
	bot.WaitCall(t, "answerCallbackQuery", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "no longer open")
	})

	bot.Say(group, 501, ownerID, "run bash again")

	second := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return len(call.Buttons()) > 0 && strings.Contains(call.Text(), "touch /tmp/fakeclaude-file-2")
	})

	bot.Tap(group, 501, ownerID, 1, second.Buttons()[0][1].Data)
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Permission deny The owner refused this.")
	})

	data, err := root.ReadFile("claude.log")
	if err != nil {
		t.Fatal(err)
	}

	var decisions []claudeEntry

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var entry claudeEntry

		err = json.Unmarshal([]byte(line), &entry)
		if err != nil {
			t.Fatal(err)
		}

		if entry.Type == "control_response" {
			decisions = append(decisions, entry)
		}
	}

	allowedInput := `{"command":"touch /tmp/fakeclaude-file-1","description":"Make a file"}`

	if len(decisions) != 2 || decisions[0].Behavior != "allow" ||
		decisions[0].UpdatedInput != allowedInput || decisions[1].Behavior != "deny" ||
		decisions[1].Message != "The owner refused this." {
		t.Fatalf("decisions of claude = %+v, want an allow with the input and a refusal", decisions)
	}

	if !reflect.DeepEqual(request.Buttons(), wantButtons) || len(edit.Buttons()) != 0 {
		t.Fatalf("buttons = %v, then %v, want Allow and Refuse, then none",
			request.Buttons(), edit.Buttons())
	}
}
