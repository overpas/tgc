//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDeletedProjectGroupIsMadeAgain(t *testing.T) {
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

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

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

	oldChat := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.DeleteChat(oldChat)
	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	retried := bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		return call.Chat() != oldChat
	})
	newChat := retried.Chat()
	link := "https://t.me/c/" + strconv.Itoa(-newChat-1000000000000) + "/"

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: "+link)
	})

	data, err := root.ReadFile(accountPath)

	var doc accountDoc

	err = errors.Join(err, json.Unmarshal(data, &doc))
	if err != nil || len(doc.Groups) != 2 || !doc.Groups[1].Forum {
		t.Fatalf("account = %+v, %v, want a second forum group of the project", doc, err)
	}

	state, err := root.ReadFile("Library/Application Support/tgc/state.json")
	if err != nil {
		t.Fatal(err)
	}

	var saved struct {
		Projects map[string]struct {
			Group struct {
				ChannelID int64 `json:"channelId"`
			} `json:"group"`
		} `json:"projects"`
	}

	err = json.Unmarshal(state, &saved)
	if err != nil || saved.Projects[project].Group.ChannelID != doc.Groups[1].ID {
		t.Fatalf("state = %s, %v, want the project mapped to group %d", state, err, doc.Groups[1].ID)
	}
}
