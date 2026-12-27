//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	settingsListText = "Settings\nfolders: 10\nkeep-days: 14\n" +
		"open-at-desk: terminal\nreadable-titles: on\nvoice-answers: off"
	settingsFilePath    = tgcFolderPath + "/settings"
	keepDaysBadText     = `keep-days must be a whole number from 1 to 365, or never, not "400"`
	keepDaysValuesText  = "keep-days: 14\nTap a value or send a whole number from 1 to 365, or never."
	recentProjectsTitle = "Recent projects:"
)

func TestSettingsCommandChangesAValueWithButtonsAndWithTypedText(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "/settings")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == settingsListText
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.ButtonData("keep-days"))

	values := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == keepDaysValuesText
	})

	bot.Tap(mainChat, 0, ownerID, 1, values.Buttons()[0][2].Data)

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "keep-days: 30."
	})

	byButton, err := root.ReadFile(settingsFilePath)
	if err != nil || string(byButton) != foldersKeepThirty {
		t.Fatalf("settings file after the tap = %q, %v, want keep-days: 30", byButton, err)
	}

	bot.Say(mainChat, 0, ownerID, "/settings")

	again := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Settings\n") &&
			strings.Contains(call.Text(), "keep-days: 30")
	})

	bot.Tap(mainChat, 0, ownerID, 2, again.ButtonData("keep-days"))
	bot.Say(mainChat, 0, ownerID, "400")

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+keepDaysBadText+noticeClose
	})

	refused, err := root.ReadFile(settingsFilePath)
	if err != nil || string(refused) != foldersKeepThirty {
		t.Fatalf("settings file after a bad value = %q, %v, want it unchanged", refused, err)
	}

	bot.Say(mainChat, 0, ownerID, "45")

	bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return call.Text() == "keep-days: 45."
	})

	typed, err := root.ReadFile(settingsFilePath)
	if err != nil || string(typed) != "folders: 10\nkeep-days: 45\n" {
		t.Fatalf("settings file after a typed value = %q, %v, want keep-days: 45", typed, err)
	}
}

func TestRunningTgcUsesASettingThatTheMacCommandChanges(t *testing.T) {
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
	prefix, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)

	for _, suffix := range []string{"-a", "-b", "-c"} {
		err = errors.Join(
			err,
			os.Mkdir(prefix+suffix, 0o750),
			root.MkdirAll(".claude/projects/p"+suffix, 0o750),
			root.WriteFile(
				".claude/projects/p"+suffix+"/a.jsonl",
				[]byte(strings.Replace(recordLine, "%s", prefix+suffix, 1)), 0o600,
			),
		)

		t.Cleanup(func() { _ = os.RemoveAll(prefix + suffix) })
	}

	if err != nil {
		t.Fatal(err)
	}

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

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == recentProjectsTitle && len(call.Buttons()) == 3
	})

	change := new(exec.Cmd)
	change.Path = binDir + "/tgc"
	change.Args = []string{change.Path, "settings", "folders", "2"}

	change.Env = append(os.Environ(), "HOME="+home)

	changeOutput, err := change.CombinedOutput()
	if err != nil || string(changeOutput) != "folders: 2\n" {
		t.Fatalf("tgc settings folders 2 = %q, %v, want folders: 2", changeOutput, err)
	}

	deadline := time.Now().Add(10 * time.Second)
	reloaded := false

	for time.Now().Before(deadline) && !reloaded {
		bot.Say(mainChat, 0, ownerID, "/new")
		time.Sleep(time.Second)

		for _, call := range bot.Calls(methodSend) {
			reloaded = reloaded || call.Text() == recentProjectsTitle && len(call.Buttons()) == 2
		}
	}

	if !reloaded {
		t.Fatal("/new still lists 3 projects 10 seconds after folders changed to 2")
	}
}
