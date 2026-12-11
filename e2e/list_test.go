//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestListShowsSessionsWithTheirState(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))
	other, otherErr := filepath.Abs("tmp-other-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		otherErr, os.Mkdir(other, 0o750),
		root.MkdirAll(".claude/projects/q", 0o750),
		root.WriteFile(
			".claude/projects/q/a.jsonl", []byte(strings.Replace(recordLine, "%s", other, 1)), 0o600,
		),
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
	t.Cleanup(func() { _ = os.RemoveAll(other) })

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

	bot.Say(mainChat, 0, ownerID, "/list")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 0 && call.Text() == textNoSessions
	})

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})
	mine := picker.ButtonData(filepath.Base(project))
	theirs := picker.ButtonData(filepath.Base(other))

	bot.Tap(mainChat, 0, ownerID, 1, mine)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/501"+noticeClose)
	})

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Tap(mainChat, 0, ownerID, 1, mine)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/502"+noticeClose)
	})

	bot.Say(group, 502, ownerID, "/close")
	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool {
		return call.Thread() == 502
	})

	stopErr := tgc.Process.Signal(os.Interrupt)
	waitErr := tgc.Wait()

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

	bot.Tap(mainChat, 0, ownerID, 1, mine)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/503"+noticeClose)
	})

	bot.Say(group, 503, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 503 && call.Text() == textHello
	})

	bot.Tap(mainChat, 0, ownerID, 1, mine)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/504"+noticeClose)
	})

	bot.Say(group, 504, ownerID, "run bash")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 504 && strings.Contains(call.Text(), "touch /tmp/fakeclaude-file-1")
	})

	bot.Tap(mainChat, 0, ownerID, 1, theirs)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/505"+noticeClose)
	})

	otherGroup := bot.Calls("createForumTopic")[4].Chat()

	bot.Say(otherGroup, 505, ownerID, "work until stopped")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 505 && strings.Contains(call.Text(), "Working")
	})

	bot.Say(mainChat, 0, ownerID, "/list")

	all := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && strings.Contains(call.Text(), "Paused")
	})

	bot.Say(group, 0, ownerID, "/list")

	inGroup := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == group && strings.Contains(call.Text(), "Paused")
	})

	lines := `<a href="https://t\.me/c/\d+/504">run bash</a> · Waits for you\n` +
		`<a href="https://t\.me/c/\d+/503">hello</a> · Ready · \d+ min\n` +
		`<a href="https://t\.me/c/\d+/501">New session</a> · Paused\n` +
		`<a href="https://t\.me/c/\d+/502">New session</a> · Ended · deleted on \d+ \w+$`

	wantAll := regexp.MustCompile(
		`^<b>` + regexp.QuoteMeta(filepath.Base(other)) + `</b>\n` +
			`<a href="https://t\.me/c/\d+/505">work until stopped</a> · Working · \d+ min\n\n` +
			`<b>` + regexp.QuoteMeta(filepath.Base(project)) + `</b>\n` + lines,
	)

	got := []any{
		stopErr, waitErr, wantAll.MatchString(all.Text()),
		regexp.MustCompile(`^` + lines).MatchString(inGroup.Text()),
	}

	if want := []any{nil, nil, true, true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("lists = %q and %q, want the states of all sessions, and in the group only its"+
			" project with no project name", all.Text(), inGroup.Text())
	}
}
