//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestStopPausesSessionAndNextMessageContinuesIt(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitSent(t, 501, textHello)

	stopErr := tgc.Process.Signal(os.Interrupt)
	waitErr := tgc.Wait()

	bot.WaitSent(t, 501, textPaused)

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

	bot.Say(group, 501, ownerID, "back again")
	bot.WaitSent(t, 501, "You said: back again")

	logData, logErr := root.ReadFile("claude.log")
	sessionID := slices.Concat(
		regexp.MustCompile(`"--session-id","([0-9a-f-]{36})"`).FindStringSubmatch(string(logData)),
		[]string{"", ""},
	)[1]

	got := []any{
		stopErr, waitErr, logErr, sessionID != "",
		strings.Contains(string(logData), `"--resume","`+sessionID+`"`),
		len(bot.Calls("closeForumTopic")),
	}

	if want := []any{nil, nil, nil, true, true, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v, a resume of the started session and no close:\n%s",
			got, want, logData)
	}
}

func TestHangUpPausesSessions(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	stopErr := tgc.Process.Signal(syscall.SIGHUP)
	waitErr := tgc.Wait()

	bot.WaitSent(t, 501, textPaused)

	got := []any{stopErr, waitErr, len(bot.Calls("closeForumTopic"))}

	if want := []any{nil, nil, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v, a clean stop that closes no topic", got, want)
	}
}

func TestPausedSessionOpenAtDeskIsNotContinued(t *testing.T) {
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

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitPicker(t)

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitStarted(t, 501)

	group := bot.Calls("createForumTopic")[0].Chat()

	stopErr := tgc.Process.Signal(os.Interrupt)
	waitErr := tgc.Wait()

	bot.WaitSent(t, 501, textPaused)

	logData, logErr := root.ReadFile("claude.log")
	sessionID := slices.Concat(
		regexp.MustCompile(`"--session-id","([0-9a-f-]{36})"`).FindStringSubmatch(string(logData)),
		[]string{"", ""},
	)[1]
	record, recordErr := json.Marshal(map[string]any{"sessionId": sessionID, "pid": os.Getpid()})

	err = errors.Join(
		stopErr, waitErr, logErr, recordErr, root.MkdirAll(".claude/sessions", 0o750),
		root.WriteFile(".claude/sessions/desk.json", record, 0o600),
	)
	if err != nil || sessionID == "" {
		t.Fatalf("prepare failed: %v, id %q:\n%s", err, sessionID, logData)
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

	bot.Say(group, 501, ownerID, "are you there")
	bot.WaitSentWith(t, 501, "open at the desk")

	logData, logErr = root.ReadFile("claude.log")

	if logErr != nil || strings.Contains(string(logData), "--resume") {
		t.Fatalf("log = %v, want no claude that resumes the session:\n%s", logErr, logData)
	}
}
