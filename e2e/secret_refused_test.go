//go:build e2e

package e2e_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	refusedProgramPath = ".tgc-standin/secrets-refused"
	failedProgramPath  = ".tgc-standin/secrets-failed"
	refusedAdvice      = "Run tgc start, and on macOS click Always Allow."
)

func TestStartFailsAndTgcStaysStoppedWhenTheReadOfTheSecretsIsRefused(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, serviceTarget}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, serviceTarget}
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

	for range 100 {
		log, _ := root.ReadFile(logFilePath)
		if strings.Count(string(log), "tgc runs.") == 1 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	binRoot, binRootErr := os.OpenRoot(binDir)
	program, programErr := binRoot.ReadFile("tgc")
	sum := sha256.Sum256(program)

	err = errors.Join(
		binRootErr, programErr,
		root.WriteFile(refusedProgramPath, []byte(hex.EncodeToString(sum[:])), 0o600),
	)
	if err != nil {
		t.Fatalf("refuse failed: %v", err)
	}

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

	got := []any{
		startErr != nil, strings.Contains(string(startOutput), refusedAdvice), statusErr,
		strings.Contains(string(statusOutput), "tgc is stopped. Last problem: "),
	}

	want := []any{true, true, nil, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstart:\n%s\nstatus:\n%s", got, want, startOutput, statusOutput)
	}
}

func TestUpdateGoesBackToTheOldTgcWhenTheReadsOfTheNewOneAreRefused(t *testing.T) {
	t.Parallel()

	binDir, newDir := t.TempDir(), t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-ldflags", oldBuildFlag, "-o", binDir+"/",
		"../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	buildNew := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	buildNew.Args = append(buildNew.Args, "-ldflags", newBuildFlag, "-o", newDir+"/", "../cmd/tgc")

	builtNew, buildNewErr := buildNew.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	binRoot, binRootErr := os.OpenRoot(binDir)
	newRoot, newRootErr := os.OpenRoot(newDir)
	newBinary, readErr := newRoot.ReadFile("tgc")

	err := errors.Join(
		buildErr, buildNewErr, rootErr, binRootErr, newRootErr, readErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s\n%s", err, built, builtNew)
	}

	releases := newFakeReleases(t, newTag, newBinary, false)
	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
		"TGC_STANDIN_RELEASES="+releases.Base(),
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

	var before []byte

	for range 100 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		before, _ = probe.CombinedOutput()
		if strings.Contains(string(before), runningState) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	oldBinary, oldErr := binRoot.ReadFile("tgc")
	sum := sha256.Sum256(newBinary)

	refuseErr := root.WriteFile(refusedProgramPath, []byte(hex.EncodeToString(sum[:])), 0o600)

	update := new(exec.Cmd)
	update.Path = binDir + "/tgc"
	update.Args = []string{update.Path, verbUpdate}
	update.Env = env

	updateOutput, updateErr := update.CombinedOutput()

	var after []byte

	for range 100 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		after, _ = probe.CombinedOutput()
		if strings.Contains(string(after), runningState) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	installed, installedErr := binRoot.ReadFile("tgc")

	got := []any{
		oldErr, refuseErr, installedErr, updateErr != nil,
		strings.Contains(string(updateOutput), refusedAdvice),
		strings.Contains(string(updateOutput), "The old tgc is back. Run tgc update again."),
		bytes.Equal(installed, oldBinary),
		strings.Contains(string(after), runningState),
	}

	want := []any{nil, nil, nil, true, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nupdate:\n%s\n%s after:\n%s",
			got, want, updateOutput, serviceName, after)
	}
}

func TestUpdateGoesBackToTheOldTgcWhenTheReadsOfTheNewOneFail(t *testing.T) {
	t.Parallel()

	binDir, newDir := t.TempDir(), t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-ldflags", oldBuildFlag, "-o", binDir+"/",
		"../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	buildNew := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	buildNew.Args = append(buildNew.Args, "-ldflags", newBuildFlag, "-o", newDir+"/", "../cmd/tgc")

	builtNew, buildNewErr := buildNew.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	binRoot, binRootErr := os.OpenRoot(binDir)
	newRoot, newRootErr := os.OpenRoot(newDir)
	newBinary, readErr := newRoot.ReadFile("tgc")

	err := errors.Join(
		buildErr, buildNewErr, rootErr, binRootErr, newRootErr, readErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s\n%s", err, built, builtNew)
	}

	releases := newFakeReleases(t, newTag, newBinary, false)
	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
		"TGC_STANDIN_RELEASES="+releases.Base(),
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

	var before []byte

	for range 100 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		before, _ = probe.CombinedOutput()
		if strings.Contains(string(before), runningState) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	oldBinary, oldErr := binRoot.ReadFile("tgc")
	sum := sha256.Sum256(newBinary)

	failErr := root.WriteFile(failedProgramPath, []byte(hex.EncodeToString(sum[:])), 0o600)

	update := new(exec.Cmd)
	update.Path = binDir + "/tgc"
	update.Args = []string{update.Path, verbUpdate}
	update.Env = env

	updateOutput, updateErr := update.CombinedOutput()

	var after []byte

	for range 100 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		after, _ = probe.CombinedOutput()
		if strings.Contains(string(after), runningState) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	installed, installedErr := binRoot.ReadFile("tgc")

	got := []any{
		oldErr, failErr, installedErr, updateErr != nil,
		strings.Contains(string(updateOutput), "tgc did not start. Look at the log: "),
		strings.Contains(string(updateOutput), "The old tgc is back."),
		bytes.Equal(installed, oldBinary),
		strings.Contains(string(after), runningState),
	}

	want := []any{nil, nil, nil, true, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nupdate:\n%s\n%s after:\n%s",
			got, want, updateOutput, serviceName, after)
	}
}
