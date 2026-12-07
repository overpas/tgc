//go:build e2e

package e2e_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestEndedTopicIsDeletedAfterKeepDays(t *testing.T) {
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
		root.MkdirAll("Library/Application Support/tgc", 0o750),
		root.WriteFile(settingsPath, []byte("keep days: 1\n"), 0o600),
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

	states := stateFile{root: root}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Say(group, 501, ownerID, "/close")

	note := bot.WaitSentWith(t, 501, "claude --resume")

	bot.WaitThreadCall(t, "closeForumTopic", 501)

	stopErr := tgc.Process.Signal(os.Interrupt)
	_ = tgc.Wait()

	state, readErr := root.ReadFile(statePath)
	moved := regexp.MustCompile(`"endedAt": "[^"]+"`).ReplaceAll(
		state, []byte(`"endedAt": "`+time.Now().AddDate(0, 0, -2).Format(time.RFC3339)+`"`),
	)

	err = errors.Join(stopErr, readErr, root.WriteFile(statePath, moved, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	secondOut, secondOutErr := root.Create("out2.txt")
	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path}
	second.Env = tgc.Env
	second.Stdout = secondOut

	err = errors.Join(secondOutErr, second.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = second.Process.Kill()
		_ = second.Wait()
	}()

	bot.WaitThreadCall(t, "deleteForumTopic", 501)

	states.WaitUntil(t, func(state string) bool { return !strings.Contains(state, `"status"`) })

	bot.Say(mainChat, 0, ownerID, "/list")
	bot.WaitSent(t, 0, "No sessions. Send /new to start one.")

	day := "This topic will be deleted on " + time.Now().AddDate(0, 0, 1).Format("2 Jan") + "."

	if !strings.Contains(note.Text(), day) {
		t.Fatalf("note = %q, want it to hold %q", note.Text(), day)
	}
}

func TestTopicDeletedByHandIsForgotten(t *testing.T) {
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
		root.MkdirAll("Library/Application Support/tgc", 0o750),
		root.WriteFile(settingsPath, []byte("keep days: 1\n"), 0o600),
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

	states := stateFile{root: root}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Say(group, 501, ownerID, "/close")
	bot.WaitThreadCall(t, "closeForumTopic", 501)

	stopErr := tgc.Process.Signal(os.Interrupt)
	_ = tgc.Wait()

	state, readErr := root.ReadFile(statePath)
	moved := regexp.MustCompile(`"endedAt": "[^"]+"`).ReplaceAll(
		state, []byte(`"endedAt": "`+time.Now().AddDate(0, 0, -2).Format(time.RFC3339)+`"`),
	)

	err = errors.Join(stopErr, readErr, root.WriteFile(statePath, moved, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	bot.ForgetTopic(501)

	secondOut, secondOutErr := root.Create("out2.txt")
	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path}
	second.Env = tgc.Env
	second.Stdout = secondOut

	err = errors.Join(secondOutErr, second.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = second.Process.Kill()
		_ = second.Wait()
	}()

	bot.WaitThreadCall(t, "deleteForumTopic", 501)

	states.WaitUntil(t, func(state string) bool { return !strings.Contains(state, `"status"`) })

	output, outErr := root.ReadFile("out2.txt")
	got := []any{
		outErr, strings.Contains(string(output), "Cannot"),
		strings.Contains(fmt.Sprint(bot.Calls(methodSend)), "Cannot"),
	}

	if want := []any{nil, false, false}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: no error in the terminal or in a topic:\n%s",
			got, want, output)
	}
}

func TestTopicDeletedByHandStopsItsRunningSession(t *testing.T) {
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
		root.MkdirAll("Library/Application Support/tgc", 0o750),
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

	states := stateFile{root: root}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.ForgetTopic(501)
	bot.Say(group, 501, ownerID, "hello")

	states.WaitUntil(t, func(state string) bool { return !strings.Contains(state, `"status"`) })

	bot.Say(mainChat, 0, ownerID, "/list")
	bot.WaitSent(t, 0, "No sessions. Send /new to start one.")

	output, outErr := root.ReadFile("out.txt")
	got := []any{outErr, strings.Contains(string(output), "Cannot")}

	if want := []any{nil, false}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: the session forgotten and no error in the terminal:\n%s",
			got, want, output)
	}
}
