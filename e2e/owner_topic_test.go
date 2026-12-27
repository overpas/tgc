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

func TestATopicOfTheOwnerIsASessionOfItsProject(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
		root.MkdirAll(tgcFolderPath, 0o750),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	bot := newFakeBotAPI()

	defer bot.Close()

	outFile, outErr := root.Create("out.txt")
	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	tgc.Stdout = outFile

	err = errors.Join(setupErr, outErr, tgc.Start())
	if err != nil {
		t.Fatalf("setup or start failed: %v\n%s", err, setupOutput)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/501"+noticeClose)
	})

	group := bot.Calls("createForumTopic")[0].Chat()

	created := bot.CreateTopicByOwner(group, "Login bug")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == created && strings.HasPrefix(call.Text(), noticeOpen+"Session in ")
	})
	bot.Say(group, created, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == created && strings.Contains(call.Text(), textHello)
	})

	leftover := bot.AddTopic()

	bot.Say(group, leftover, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == leftover && strings.Contains(call.Text(), textHello)
	})

	stopErr := tgc.Process.Signal(os.Interrupt)
	waitErr := tgc.Wait()
	offline := bot.CreateTopicByOwner(group, "Made while tgc was stopped")

	secondOut, secondOutErr := root.Create("out2.txt")
	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path}
	second.Env = tgc.Env
	second.Stdout = secondOut

	err = errors.Join(stopErr, waitErr, secondOutErr, second.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = second.Process.Kill()
		_ = second.Wait()
	}()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == offline && strings.HasPrefix(call.Text(), noticeOpen+"Session in ")
	})

	if made, renames := bot.Calls("createForumTopic"), bot.Calls("editForumTopic"); len(made) != 1 ||
		len(renames) != 0 {
		t.Fatalf("topics made = %+v, renames = %+v", made, renames)
	}
}
