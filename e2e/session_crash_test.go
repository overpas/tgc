//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestKilledTgcPausesOpenSessionsAtNextStart(t *testing.T) {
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

	bot.Say(group, 501, ownerID, "keep working")
	bot.WaitSentWith(t, 501, "Working")

	states.WaitUntil(t, func(state string) bool {
		return regexp.MustCompile(`"progressMessageId": [1-9]`).MatchString(state)
	})

	killErr := tgc.Process.Kill()
	_ = tgc.Wait()

	logData, logErr := root.ReadFile("claude.log")
	pids := slices.Concat(
		regexp.MustCompile(`"pid":(\d+)`).FindStringSubmatch(string(logData)), []string{"", "0"},
	)
	leftover, convErr := strconv.Atoi(pids[1])
	running := syscall.Kill(leftover, 0)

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

	bot.WaitSent(t, 501, textPaused)

	edit := bot.WaitCall(t, methodEdit, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Stopped")
	})

	ended := processID(leftover).WaitEnded()

	bot.Say(group, 501, ownerID, "after the crash")
	bot.WaitSent(t, 501, "You said: after the crash")

	got := []any{
		killErr, logErr, convErr, running, ended, edit.Chat() == group, len(edit.Buttons()),
	}

	if want := []any{nil, nil, nil, nil, true, true, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a running leftover that tgc stops, and the progress message"+
			" changed to Stopped with no buttons", got, want)
	}
}
