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
	"strings"
	"testing"
	"time"
)

func TestFailedSignOutBeforeTelegramChangedStartsTgcInTheBackgroundAgain(t *testing.T) {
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

	first := new(exec.Cmd)
	first.Path = binDir + "/" + serviceName
	first.Args = []string{first.Path, inspectVerb, target}
	first.Env = env

	firstOutput, firstErr := first.CombinedOutput()
	valid, readErr := root.ReadFile(accountPath)
	breakErr := root.WriteFile(accountPath, []byte("not json"), 0o600)
	noApp := slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		return strings.HasPrefix(entry, "TGC_API_ID=") || strings.HasPrefix(entry, "TGC_API_HASH=")
	})

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = noApp
	signout.Stdin = strings.NewReader("")

	signoutOutput, signoutErr := signout.CombinedOutput()
	mendErr := root.WriteFile(accountPath, valid, 0o600)
	pidPattern := regexp.MustCompile(pidPattern)
	firstPid := slices.Concat(pidPattern.FindStringSubmatch(string(firstOutput)), []string{"", "0"})[1]
	newPid := ""

	for range 60 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		output, _ := probe.CombinedOutput()

		newPid = slices.Concat(pidPattern.FindStringSubmatch(string(output)), []string{"", ""})[1]
		if strings.Contains(string(output), runningText) && newPid != "" && newPid != firstPid {
			break
		}

		time.Sleep(500 * time.Millisecond)
	}

	got := []any{
		firstErr, readErr, breakErr, mendErr, signoutErr != nil, newPid != "" && newPid != firstPid,
		strings.Contains(string(signoutOutput), "tgc runs in the background again."),
	}

	want := []any{nil, nil, nil, nil, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsignout:\n%s", got, want, signoutOutput)
	}
}

func TestFailedSignOutAfterTelegramEndedTheSignInLeavesTgcStopped(t *testing.T) {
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

	blockErr := errors.Join(
		root.Remove(agentPath),
		root.Mkdir(agentPath, 0o750),
		root.WriteFile(agentPath+"/keep", []byte("x"), 0o600),
	)

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = env
	signout.Stdin = strings.NewReader("")

	signoutOutput, signoutErr := signout.CombinedOutput()

	after := new(exec.Cmd)
	after.Path = binDir + "/" + serviceName
	after.Args = []string{after.Path, inspectVerb, target}
	after.Env = env

	afterOutput, afterErr := after.CombinedOutput()
	code := 0

	exit, isExit := errors.AsType[*exec.ExitError](afterErr)
	if isExit {
		code = exit.ExitCode()
	}

	got := []any{
		blockErr, signoutErr != nil, code == notLoadedExit,
		strings.Contains(string(afterOutput), notLoadedText),
		strings.Contains(string(signoutOutput), "tgc is stopped. Run tgc signout again."),
	}

	want := []any{nil, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsignout:\n%s", got, want, signoutOutput)
	}
}

func TestSignOutStartsTgcInTheBackgroundAgainWhenTheLockFileCannotBeOpened(t *testing.T) {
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

	runs := false

	for range 100 {
		status := new(exec.Cmd)
		status.Path = binDir + "/tgc"
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		statusOutput, _ := status.CombinedOutput()
		if strings.Contains(string(statusOutput), "tgc runs in the background since") {
			runs = true

			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	breakErr := errors.Join(
		root.Remove(tgcFolderPath+"/lock"), root.Mkdir(tgcFolderPath+"/lock", 0o750),
	)

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = env
	signout.Stdin = strings.NewReader("")

	signoutOutput, signoutErr := signout.CombinedOutput()
	after := new(exec.Cmd)
	after.Path = binDir + "/" + serviceName
	after.Args = []string{after.Path, inspectVerb, target}
	after.Env = env

	afterOutput, afterErr := after.CombinedOutput()

	got := []any{
		runs, breakErr, signoutErr != nil,
		afterErr == nil && !strings.Contains(string(afterOutput), "Could not find"),
		strings.Contains(string(signoutOutput), "tgc runs in the background again."),
		strings.Contains(string(signoutOutput), "lock tgc"),
	}

	want := []any{true, nil, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsignout:\n%s", got, want, signoutOutput)
	}
}
