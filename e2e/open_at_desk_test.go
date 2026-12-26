//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const deskWindowsPath = ".tgc-standin/desk-windows"

func TestDeskCommandOpensAWindowAndTheTopicFollowsTheSessionAtTheDesk(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)

	t.Cleanup(func() { _ = os.RemoveAll(home) })

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr, homeErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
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

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	logData, logErr := root.ReadFile("claude.log")
	sessionID := regexp.MustCompile(`"--session-id","([0-9a-f-]{36})"`).
		FindStringSubmatch(string(logData))

	if logErr != nil || len(sessionID) != 2 {
		t.Fatalf("log = %v, want the id of the started session:\n%s", logErr, logData)
	}

	bot.Say(group, 501, ownerID, "/desk")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"Opening this session at the desk."+noticeClose &&
			call.Thread() == 501
	})

	wantWindow := "terminal " + binDir + "/claude --resume " + sessionID[1] + " " + project + "\n"

	var windows []byte

	for range 500 {
		windows, _ = root.ReadFile(deskWindowsPath)
		if len(windows) > 0 {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if string(windows) != wantWindow {
		t.Fatalf("windows = %q, want %q", windows, wantWindow)
	}

	pid := strconv.Itoa(os.Getpid())
	transcripts := ".claude/projects/" +
		regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(project, "-")

	err = errors.Join(
		root.MkdirAll(transcripts, 0o750),
		root.WriteFile(transcripts+"/"+sessionID[1]+".jsonl", []byte("{}\n"), 0o600),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"`+sessionID[1]+`","cwd":"`+project+`",`+
				`"kind":"interactive","entrypoint":"cli","name":"Own work","nameSource":"user"}`), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	listed := false

	for range 10 {
		bot.Say(mainChat, 0, ownerID, "/list")
		time.Sleep(1500 * time.Millisecond)

		listed = slices.ContainsFunc(bot.Calls(methodSend), func(call fakeCall) bool {
			return strings.Contains(call.Text(), "· desk ·")
		})
		if listed {
			break
		}
	}

	if closed := bot.Calls("closeForumTopic"); !listed || len(closed) != 0 {
		t.Fatalf("listed as a desk session %v, closed topics %v, want the open topic", listed, closed)
	}
}

func TestOpenAtDeskButtonOfTheEndNoteOpensAWindowAndGoesAway(t *testing.T) {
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
		root.MkdirAll(".claude/sessions", 0o750),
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

	err = root.WriteFile(settingsFilePath, []byte("open-at-desk: desktop-app\n"), 0o600)
	if err != nil {
		t.Fatal(err)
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

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	logData, logErr := root.ReadFile("claude.log")
	sessionID := regexp.MustCompile(`"--session-id","([0-9a-f-]{36})"`).
		FindStringSubmatch(string(logData))

	if logErr != nil || len(sessionID) != 2 {
		t.Fatalf("log = %v, want the id of the started session:\n%s", logErr, logData)
	}

	bot.Say(group, 501, ownerID, "/close")

	note := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.ButtonData("Open at desk") != ""
	})

	bot.Tap(group, 501, ownerID, 77, note.ButtonData("Open at desk"))
	bot.WaitCall(t, "editMessageReplyMarkup", func(call fakeCall) bool {
		return call.Params[keyMessageID] == float64(77) && len(call.Buttons()) == 0
	})

	wantWindow := "desktop-app " + binDir + "/claude --desktop --resume " + sessionID[1] + " " +
		project + "\n"

	windows, err := root.ReadFile(deskWindowsPath)
	if err != nil || string(windows) != wantWindow {
		t.Fatalf("windows = %q, %v, want %q", windows, err, wantWindow)
	}
}

func TestDeskWindowThatCannotOpenLeavesTheSessionForTheNextMessage(t *testing.T) {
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
		root.MkdirAll(".claude/sessions", 0o750),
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

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == textHello && call.Thread() == 501
	})

	err = root.WriteFile(".tgc-standin/desk-window-failure", []byte("no window here"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	failure := noticeOpen + "Cannot open the session at the desk: no window here. To continue there: "

	bot.Say(group, 501, ownerID, "/desk")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && strings.HasPrefix(call.Text(), failure)
	})
	bot.Say(group, 501, ownerID, "again")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "You said: again" && call.Thread() == 501
	})
}
