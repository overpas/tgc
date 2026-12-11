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
	"time"
)

const (
	appEnvID   = "TGC_API_ID=12345"
	appEnvHash = "TGC_API_HASH=abcdef"
	recordLine = `{"type":"user","cwd":"%s","sessionId":"s1"}` + "\n"
)

func TestRunWithoutSetupFails(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	run := new(exec.Cmd)
	run.Path = binDir + "/tgc"
	run.Args = []string{run.Path}

	run.Env = append(os.Environ(), "HOME="+t.TempDir(), appEnvID, appEnvHash)

	output, runErr := run.CombinedOutput()

	if runErr == nil || !strings.Contains(string(output), "tgc setup") {
		t.Fatalf("tgc = %v, want an error that tells to run setup first:\n%s", runErr, output)
	}
}

func TestBadFoldersSettingStopsStart(t *testing.T) {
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

	err = root.WriteFile(settingsPath, []byte("folders: 500\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	run := new(exec.Cmd)
	run.Path = binDir + "/tgc"
	run.Args = []string{run.Path}

	run.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	output, runErr := run.CombinedOutput()

	if runErr == nil || !strings.Contains(string(output), "folders") {
		t.Fatalf("tgc = %v, want an error that names folders:\n%s", runErr, output)
	}
}

func TestSecondRunFailsWhileOneRuns(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "/start")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "/new")
	})

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path}

	second.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
	)

	output, secondErr := second.CombinedOutput()

	if secondErr == nil || !strings.Contains(string(output), "already runs") {
		t.Fatalf("second tgc = %v, want an error that says tgc already runs:\n%s", secondErr, output)
	}
}

func TestNewListsRecentProjectsNewestFirst(t *testing.T) {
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

	other := project + "-other"
	worktree := filepath.Join(project, ".claude", "worktrees", "wt")
	now := time.Now()

	err = errors.Join(
		os.Mkdir(other, 0o750),
		os.MkdirAll(worktree, 0o750),
		os.WriteFile(
			filepath.Join(worktree, ".git"), []byte("gitdir: "+project+"/.git/worktrees/wt\n"), 0o600,
		),
		root.WriteFile(
			".claude/projects/p/b.jsonl", []byte(strings.Replace(recordLine, "%s", worktree, 1)), 0o600,
		),
		root.WriteFile(
			".claude/projects/p/c.jsonl", []byte(strings.Replace(recordLine, "%s", other, 1)), 0o600,
		),
		root.WriteFile(
			".claude/projects/p/d.jsonl", []byte(strings.Replace(recordLine, "%s", home, 1)), 0o600,
		),
		root.WriteFile(
			".claude/projects/p/e.jsonl",
			[]byte(strings.Replace(recordLine, "%s", filepath.Join(home, "gone"), 1)), 0o600,
		),
		root.Chtimes(".claude/projects/p/a.jsonl", now.Add(-3*time.Hour), now.Add(-3*time.Hour)),
		root.Chtimes(".claude/projects/p/b.jsonl", now.Add(-1*time.Hour), now.Add(-1*time.Hour)),
		root.Chtimes(".claude/projects/p/c.jsonl", now.Add(-2*time.Hour), now.Add(-2*time.Hour)),
		root.Chtimes(".claude/projects/p/d.jsonl", now.Add(-10*time.Minute), now.Add(-10*time.Minute)),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(other) })

	bot.Say(mainChat, 0, ownerID, "/start")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "/new")
	})

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	rows := list.Buttons()
	labels := make([]string, 0, len(rows))

	for _, row := range rows {
		labels = append(labels, row[0].Text)
	}

	want := []string{filepath.Base(project), filepath.Base(other)}
	if !reflect.DeepEqual(labels, want) || list.Chat() != mainChat {
		t.Fatalf("buttons = %v, want %v (a worktree counts as its repository, newest first)",
			labels, want)
	}
}

func TestNewWithNoRecentProjectExplainsWhatToDo(t *testing.T) {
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

	err = root.Remove(".claude/projects/p/a.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	bot.Say(mainChat, 0, ownerID, "/new")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "agent session in a folder at the desk")
	})
}

func TestTapMakesGroupOnceAndTopicEachTime(t *testing.T) {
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

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)
	bot.WaitCall(t, "createForumTopic", func(fakeCall) bool {
		return len(bot.Calls("createForumTopic")) == 2
	})

	data, err := root.ReadFile(accountPath)

	var doc accountDoc

	err = errors.Join(err, json.Unmarshal(data, &doc))
	if err != nil || len(doc.Groups) != 2 || len(doc.Communities[0].Chats) != 3 {
		t.Fatalf("account = %+v, %v, want the group tgc and one group of the project", doc, err)
	}

	botName := doc.Bots[0].UserName
	wantGroup := docGroup{
		ID: doc.Groups[1].ID, AccessHash: doc.Groups[1].AccessHash,
		Title: filepath.Base(project), About: project, Forum: true,
		Members: []string{botName}, Admins: []string{botName},
		Rights: []string{"manageTopics", "deleteMessages", "pinMessages"},
	}

	if !reflect.DeepEqual(doc.Groups[1], wantGroup) {
		t.Fatalf("project group = %+v, want %+v", doc.Groups[1], wantGroup)
	}

	linked := doc.Communities[0].Chats[2]
	topics := bot.Calls("createForumTopic")

	if linked.Kind != "group" || linked.ID != wantGroup.ID ||
		topics[0].Params["name"] != "New session" || topics[1].Chat() != group {
		t.Fatalf("linked = %+v, topics = %+v, want the group linked and two topics in it", linked, topics)
	}
}
