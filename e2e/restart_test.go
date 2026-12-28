//go:build e2e

package e2e_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const (
	notificationsPath = ".tgc-standin/notifications"
	refusedText       = "tgc stopped: Telegram refuses the bot token. Run tgc setup again."
)

func TestKilledTgcStartsAgainAndPausesTheSessions(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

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

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textHello
	})

	pidPattern := regexp.MustCompile(pidPattern)
	firstPrint := new(exec.Cmd)
	firstPrint.Path = binDir + "/" + serviceName
	firstPrint.Args = []string{firstPrint.Path, inspectVerb, target}
	firstPrint.Env = env

	firstOutput, firstErr := firstPrint.CombinedOutput()
	firstPid := slices.Concat(pidPattern.FindStringSubmatch(string(firstOutput)), []string{"", "0"})[1]
	killedPid, convErr := strconv.Atoi(firstPid)

	killErr := syscall.Kill(killedPid, syscall.SIGKILL)
	newPid := ""

	deadline := time.Now().Add(30 * time.Second)

	for time.Now().Before(deadline) {
		printed := new(exec.Cmd)
		printed.Path = binDir + "/" + serviceName
		printed.Args = []string{printed.Path, inspectVerb, target}
		printed.Env = env

		printOutput, _ := printed.CombinedOutput()

		newPid = slices.Concat(pidPattern.FindStringSubmatch(string(printOutput)), []string{"", ""})[1]
		if newPid != "" && newPid != firstPid {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textPaused
	})

	got := []any{firstErr, convErr, killErr, newPid != "" && newPid != firstPid}

	want := []any{nil, nil, nil, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a new process within 30 seconds after a kill", got, want)
	}
}

func TestProblemOfTheOwnerStopsTgcWithANotificationAndStartRunsItAgain(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	bot.refuseToken = true

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	var notifications []byte

	for range 400 {
		notifications, _ = root.ReadFile(notificationsPath)
		if strings.Contains(string(notifications), refusedText) {
			break
		}

		time.Sleep(50 * time.Millisecond)
	}

	logData, logErr := root.ReadFile(logFilePath)

	var (
		statusOutput []byte
		statusErr    error
	)

	for range 100 {
		status := new(exec.Cmd)
		status.Path = binDir + "/tgc"
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		statusOutput, statusErr = status.CombinedOutput()
		if strings.Contains(string(statusOutput), "tgc is stopped") {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	time.Sleep(20 * time.Second)

	printed := new(exec.Cmd)
	printed.Path = binDir + "/" + serviceName
	printed.Args = []string{printed.Path, inspectVerb, target}
	printed.Env = env

	printOutput, printErr := printed.CombinedOutput()
	laterNotifications, laterErr := root.ReadFile(notificationsPath)

	working := newFakeBotAPI()

	t.Cleanup(working.Close)

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + working.URL()})

	startOutput, startErr := start.CombinedOutput()

	working.Say(mainChat, 0, ownerID, "/start")
	working.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "/new")
	})

	got := []any{
		strings.Contains(string(notifications), refusedText), logErr, statusErr, printErr, laterErr,
		strings.Contains(string(logData), refusedText),
		strings.Contains(string(statusOutput), "tgc is stopped") &&
			strings.Contains(string(statusOutput), "Telegram refuses the bot token"),
		strings.Contains(string(printOutput), notRunningText),
		string(laterNotifications) == string(notifications), startErr,
	}

	want := []any{true, nil, nil, nil, nil, true, true, true, true, nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nnotifications:\n%s\nlog:\n%s\nstatus:\n%s\n"+
			"print:\n%s\nstart:\n%s",
			got, want, notifications, logData, statusOutput, printOutput, startOutput)
	}
}

func TestTgcConnectsWhenTelegramAnswersAfterTheStartWithNoNotification(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	var answering atomic.Bool

	botURL, parseErr := url.Parse(bot.URL())
	if parseErr != nil {
		t.Fatal(parseErr)
	}

	forward := httputil.NewSingleHostReverseProxy(botURL)
	proxy := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if answering.Load() {
			forward.ServeHTTP(res, req)

			return
		}

		connection, _, hijackErr := http.NewResponseController(res).Hijack()
		if hijackErr == nil {
			_ = connection.Close()
		}
	}))

	t.Cleanup(proxy.Close)

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + proxy.URL})
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	time.Sleep(3500 * time.Millisecond)

	_, earlyErr := root.Stat(notificationsPath)

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	answering.Store(true)

	bot.Say(mainChat, 0, ownerID, "/start")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.Contains(call.Text(), "/new")
	})

	got := []any{
		errors.Is(earlyErr, os.ErrNotExist), statusErr,
		strings.Contains(string(statusOutput), "tgc runs in the background since"),
	}

	want := []any{true, nil, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: no notification and a running tgc\n%s", got, want, statusOutput)
	}
}
