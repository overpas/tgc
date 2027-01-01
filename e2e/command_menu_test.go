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

func TestCommandMenuListsTheTopicCommandsAndTheyWorkOnlyInASessionTopic(t *testing.T) {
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

	menu := bot.WaitCall(t, "setMyCommands", func(call fakeCall) bool {
		scope, _ := call.Params["scope"].(map[string]any)

		return scope["type"] == "all_group_chats"
	})

	private := bot.WaitCall(t, "setMyCommands", func(call fakeCall) bool {
		scope, _ := call.Params["scope"].(map[string]any)

		return scope["type"] == "all_private_chats"
	})

	listed, _ := menu.Params["commands"].([]any)
	privateListed, _ := private.Params["commands"].([]any)
	names := make([]string, 0, len(listed))
	privateNames := make([]string, 0, len(privateListed))

	for _, item := range listed {
		command, _ := item.(map[string]any)
		name, _ := command["command"].(string)
		names = append(names, name)
	}

	for _, item := range privateListed {
		command, _ := item.(map[string]any)
		name, _ := command["command"].(string)
		privateNames = append(privateNames, name)
	}

	for _, command := range []string{"stop", "mode", "effort", "status", "desk", "commands"} {
		bot.Say(mainChat, 0, ownerID, "/"+command)

		bot.WaitCall(t, methodSend, func(call fakeCall) bool {
			return call.Chat() == mainChat &&
				call.Text() == noticeOpen+"/"+command+" works only in a session topic."+noticeClose
		})
	}

	bot.Say(mainChat, 0, ownerID, "/model")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && strings.HasPrefix(call.Text(), "Model: Haiku 5.5\n") &&
			len(call.Buttons()) > 0
	})

	bot.Say(group, 0, ownerID, "/mode")

	general := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == group &&
			call.Text() == noticeOpen+"/mode works only in a session topic."+noticeClose
	})

	want := []string{
		"stop", "mode", "model", "effort", "status", "desk", "commands", "close", "new", "list",
	}

	if !reflect.DeepEqual(names, want) || general.Thread() != 0 ||
		!reflect.DeepEqual(privateNames, []string{"new", "list", "settings", "model"}) {
		t.Fatalf("menus = %v and %v, want the commands of a topic, then new and list in a group,"+
			" and new, list, settings and model in a private chat", names, privateNames)
	}
}
