//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	setupDone     = "Setup is complete. tgc runs in the background and starts at each login."
	verbStatus    = "status"
	verbStop      = "stop"
	verbStart     = "start"
	uninstallVerb = "uninstall"
	textBack      = "You said: back again"
)

func TestSetupStartsTgcInTheBackgroundWithItsAgentFile(t *testing.T) {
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

	agent, agentErr := root.ReadFile(agentPath)
	agentInfo, infoErr := root.Stat(agentPath)
	resolved, resolveErr := filepath.EvalSymlinks(binDir + "/tgc")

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

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	marker, markerErr := root.ReadFile("claude.log.marker")

	got := []any{
		agentErr, infoErr, resolveErr, statusErr, markerErr, len(marker), agentInfo.Mode().Perm(),
		strings.Contains(string(agent), fmt.Sprintf(agentProgramFmt, resolved)),
		strings.Contains(string(agent), agentPathStart+binDir),
		strings.Contains(string(agent), fmt.Sprintf(agentVariableFmt, "TGC_API_ID", "12345")),
		strings.Contains(string(agent), fmt.Sprintf(agentVariableFmt, "TGC_API_HASH", "abcdef")),
		strings.Contains(string(setupOutput), setupDone),
		strings.Contains(string(setupOutput), "Main chat: https://t.me/tgc_"),
		strings.Contains(string(setupOutput), "tgc status") &&
			strings.Contains(string(setupOutput), "tgc stop") &&
			strings.Contains(string(setupOutput), "tgc start"),
		strings.Contains(string(statusOutput), "tgc runs in the background since"),
		strings.Contains(string(statusOutput), filepath.Join(home, logFilePath)),
	}

	want := []any{
		nil, nil, nil, nil, nil, 0, os.FileMode(0o600),
		true, true, true, true, true, true, true, true, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: the agent file of the setup, its last message, the "+
			"status of a running tgc and no background marker in the environment of claude\n%s\n%s\n%s",
			got, want, agent, setupOutput, statusOutput)
	}
}

func TestNoVerbWhileTgcRunsInTheBackgroundNamesStop(t *testing.T) {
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

	bare := new(exec.Cmd)
	bare.Path = binDir + "/tgc"
	bare.Args = []string{bare.Path}
	bare.Env = env

	bareOutput, bareErr := bare.CombinedOutput()

	if bareErr != nil || !strings.Contains(string(bareOutput), "runs in the background") ||
		!strings.Contains(string(bareOutput), "tgc stop") {
		t.Fatalf("tgc with no verb = %v:\n%s\nwant a note that names tgc stop", bareErr, bareOutput)
	}
}

func TestStopPausesTheSessionsAndStartRunsTgcAgain(t *testing.T) {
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

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, verbStop}
	stop.Env = env

	stopOutput, stopErr := stop.CombinedOutput()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textPaused
	})

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	stoppedOutput, stoppedErr := status.CombinedOutput()

	stopTwice := new(exec.Cmd)
	stopTwice.Path = binDir + "/tgc"
	stopTwice.Args = []string{stopTwice.Path, verbStop}
	stopTwice.Env = env

	twiceOutput, twiceErr := stopTwice.CombinedOutput()

	const (
		snapshot = "run-before-start.json"
		wrapper  = "capture-service-load"
	)

	err = root.WriteFile(wrapper, []byte(`#!/bin/sh
case "$1 ${2:-}" in
	bootstrap\ *|--user\ start) cp "$TGC_TEST_RUN_FILE" "$TGC_TEST_RUN_SNAPSHOT" || exit 1 ;;
esac
exec "$TGC_TEST_SERVICE" "$@"
`), 0o600)
	if err != nil {
		t.Fatalf("write service wrapper: %v", err)
	}

	err = root.Chmod(wrapper, 0o700)
	if err != nil {
		t.Fatalf("make service wrapper executable: %v", err)
	}

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = slices.Clone(env)
	start.Env = append(
		start.Env, serviceSwitch+"="+filepath.Join(home, wrapper),
		"TGC_TEST_SERVICE="+binDir+"/"+serviceName,
		"TGC_TEST_RUN_FILE="+filepath.Join(home, tgcFolderPath, "run.json"),
		"TGC_TEST_RUN_SNAPSHOT="+filepath.Join(home, snapshot),
	)

	startOutput, startErr := start.CombinedOutput()

	data, readErr := root.ReadFile(snapshot)

	var pending struct {
		StartedAt time.Time `json:"startedAt"`
	}

	err = errors.Join(startErr, readErr, json.Unmarshal(data, &pending))
	if err != nil || !pending.StartedAt.IsZero() {
		t.Fatalf("start = %v: %s, run before service load = %s, want no start time",
			err, startOutput, data)
	}

	bot.Say(group, 501, ownerID, "back again")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textBack
	})

	runningStatus := new(exec.Cmd)
	runningStatus.Path = binDir + "/tgc"
	runningStatus.Args = []string{runningStatus.Path, verbStatus}
	runningStatus.Env = env

	runningOutput, runningErr := runningStatus.CombinedOutput()

	got := []any{
		stopErr, stoppedErr, twiceErr, startErr, runningErr,
		strings.Contains(string(stoppedOutput), "tgc is stopped"),
		strings.Contains(string(twiceOutput), "does not run in the background"),
		strings.Contains(string(runningOutput), "tgc runs in the background since"),
	}

	want := []any{nil, nil, nil, nil, nil, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstop:\n%s\nstatus:\n%s\nsecond stop:\n%s\nstart:\n%s\n"+
			"status after start:\n%s",
			got, want, stopOutput, stoppedOutput, twiceOutput, startOutput, runningOutput)
	}
}

func TestStartWithoutSetupStartsNothing(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()
	env := append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	root, rootErr := os.OpenRoot(home)
	_, agentErr := root.Stat(agentPath)

	got := []any{
		startErr == nil,
		strings.Contains(string(startOutput), "tgc is not set up. Run tgc setup first."),
		statusErr, strings.Contains(string(statusOutput), "tgc is not set up"), rootErr,
		errors.Is(agentErr, os.ErrNotExist),
	}

	want := []any{false, true, nil, true, nil, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstart:\n%s\nstatus:\n%s", got, want, startOutput, statusOutput)
	}
}

func TestUnknownVerbNamesAllVerbs(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	unknown := new(exec.Cmd)
	unknown.Path = binDir + "/tgc"
	unknown.Args = []string{unknown.Path, "launch"}

	unknown.Env = append(os.Environ(), "HOME="+t.TempDir())

	output, unknownErr := unknown.CombinedOutput()

	var missing []string

	for _, verb := range []string{
		setupVerb, verbStart, verbStop, verbStatus, signoutVerb, uninstallVerb, "version",
	} {
		if !strings.Contains(string(output), verb) {
			missing = append(missing, verb)
		}
	}

	if unknownErr == nil || len(missing) != 0 {
		t.Fatalf("tgc launch = %v:\n%s\nwant an error that names each verb, missing %v",
			unknownErr, output, missing)
	}
}

func TestSecondSetupWhileTgcRunsInTheBackgroundStartsItAgain(t *testing.T) {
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

	firstPrint := new(exec.Cmd)
	firstPrint.Path = binDir + "/" + serviceName
	firstPrint.Args = []string{firstPrint.Path, inspectVerb, target}
	firstPrint.Env = env

	firstOutput, firstErr := firstPrint.CombinedOutput()

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path, setupVerb}
	second.Env = env

	secondOutput, secondErr := second.CombinedOutput()

	secondPrint := new(exec.Cmd)
	secondPrint.Path = binDir + "/" + serviceName
	secondPrint.Args = []string{secondPrint.Path, inspectVerb, target}
	secondPrint.Env = env

	printOutput, printErr := secondPrint.CombinedOutput()

	pidPattern := regexp.MustCompile(pidPattern)
	firstPid := pidPattern.FindSubmatch(firstOutput)
	secondPid := pidPattern.FindSubmatch(printOutput)

	err = errors.Join(setupErr, firstErr, secondErr, printErr)
	if err != nil {
		t.Fatalf("setup = %v\n%s\n%s", err, setupOutput, secondOutput)
	}

	if firstPid == nil || secondPid == nil || string(firstPid[1]) == string(secondPid[1]) ||
		!strings.Contains(string(secondOutput), setupDone) {
		t.Fatalf("pids = %s, %s, want a new process after the second setup:\n%s",
			firstOutput, printOutput, secondOutput)
	}
}

func TestTerminalRunBlocksSetupAndUninstall(t *testing.T) {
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

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, verbStop}
	stop.Env = env

	stopOutput, stopErr := stop.CombinedOutput()
	agentBefore, beforeErr := root.ReadFile(agentPath)

	outFile, outErr := root.Create("out.txt")
	terminalRun := new(exec.Cmd)
	terminalRun.Path = binDir + "/tgc"
	terminalRun.Args = []string{terminalRun.Path}
	terminalRun.Env = env
	terminalRun.Stdout = outFile

	err = errors.Join(setupErr, stopErr, beforeErr, outErr, terminalRun.Start())
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s\n%s", err, setupOutput, stopOutput)
	}

	defer func() {
		_ = terminalRun.Process.Kill()
		_ = terminalRun.Wait()
	}()

	var terminalStatus []byte

	for range 250 {
		status := new(exec.Cmd)
		status.Path = binDir + "/tgc"
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		terminalStatus, _ = status.CombinedOutput()
		if strings.Contains(string(terminalStatus), "runs in a terminal") {
			break
		}

		time.Sleep(40 * time.Millisecond)
	}

	blockedSetup := new(exec.Cmd)
	blockedSetup.Path = binDir + "/tgc"
	blockedSetup.Args = []string{blockedSetup.Path, setupVerb}
	blockedSetup.Env = env

	setupRefusal, setupRefusalErr := blockedSetup.CombinedOutput()

	blockedUninstall := new(exec.Cmd)
	blockedUninstall.Path = binDir + "/tgc"
	blockedUninstall.Args = []string{blockedUninstall.Path, uninstallVerb}
	blockedUninstall.Env = env
	blockedUninstall.Stdin = strings.NewReader("yes\ndelete\n")

	uninstallRefusal, uninstallRefusalErr := blockedUninstall.CombinedOutput()

	agentAfter, afterErr := root.ReadFile(agentPath)
	_, tokenErr := root.Stat(botStorePath)

	printed := new(exec.Cmd)
	printed.Path = binDir + "/" + serviceName
	printed.Args = []string{printed.Path, inspectVerb, target}
	printed.Env = env

	printedOutput, printedErr := printed.CombinedOutput()
	exitCode := 0

	exit, isExit := errors.AsType[*exec.ExitError](printedErr)
	if isExit {
		exitCode = exit.ExitCode()
	}

	unloaded := exitCode == notLoadedExit && strings.Contains(string(printedOutput), notLoadedText)

	got := []any{
		strings.Contains(string(terminalStatus), "runs in a terminal"),
		setupRefusalErr == nil, strings.Contains(string(setupRefusal), "Ctrl+C"),
		uninstallRefusalErr == nil, strings.Contains(string(uninstallRefusal), "Ctrl+C"),
		afterErr, string(agentAfter) == string(agentBefore), tokenErr, unloaded,
	}

	want := []any{true, false, true, false, true, nil, true, nil, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: refusals that name Ctrl+C and nothing changed\n%s\n%s",
			got, want, setupRefusal, uninstallRefusal)
	}

	_ = syscall.Kill(terminalRun.Process.Pid, syscall.SIGTERM)
}
