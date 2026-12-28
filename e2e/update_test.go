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
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	verbUpdate   = "update"
	oldBuildFlag = "-X main.version=0.1.0"
	newBuildFlag = "-X main.version=0.2.0"
	newTag       = "v0.2.0"
	runningState = runningText
	latestLine   = "tgc 0.1.0 is the latest version."
)

func TestUpdateReplacesTgcAndStartsTheNewOneInTheBackground(t *testing.T) {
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

	for range 100 {
		record, _ := root.ReadFile(readRecordPath)
		if strings.Count(string(record), "run ") == 2 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	removeErr := root.Remove(readRecordPath)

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
		if strings.Contains(string(after), runningState) && !bytes.Equal(before, after) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	version := new(exec.Cmd)
	version.Path = binDir + "/tgc"
	version.Args = []string{version.Path, "version"}
	version.Env = env

	versionOutput, versionErr := version.CombinedOutput()
	hidden, globErr := filepath.Glob(filepath.Join(binDir, ".tgc.*"))
	installed, installedErr := binRoot.ReadFile("tgc")

	for range 100 {
		record, _ := root.ReadFile(readRecordPath)
		if strings.Count(string(record), "run ") == 2 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	record, recordErr := root.ReadFile(readRecordPath)
	reads := strings.Split(strings.TrimSpace(string(record)), "\n")
	slices.Sort(reads)

	stops, stopsErr := root.ReadFile(stopRecordPath)
	oldSum := sha256.Sum256(oldBinary)

	got := []any{
		updateErr, versionErr, globErr, installedErr, oldErr, stopsErr,
		string(stops) == hex.EncodeToString(oldSum[:])+"\n",
		len(hidden), bytes.Equal(installed, newBinary),
		strings.Contains(string(updateOutput), "tgc is updated to 0.2.0."),
		strings.Contains(string(updateOutput), "Always Allow"),
		strings.TrimSpace(string(versionOutput)),
		strings.Contains(string(after), runningState),
		bytes.Equal(before, after),
		removeErr, recordErr, strings.Join(reads, ", "),
	}

	want := []any{
		nil, nil, nil, nil, nil, nil, true, 0, true, true, passwordPromptNamed, "tgc 0.2.0", true, false,
		nil, nil, "run account-session, run bot-token",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nupdate:\n%s\n%s before:\n%s\nafter:\n%s",
			got, want, updateOutput, serviceName, before, after)
	}
}

func TestUpdateRefusesWithoutChangingAnything(t *testing.T) {
	t.Parallel()

	scenarios := []struct {
		name    string
		flags   string
		tag     string
		corrupt bool
		fails   bool
		output  string
		copied  bool
	}{
		{"checksum mismatch", oldBuildFlag, newTag, true, true, "checksum", false},
		{"latest equals the running version", oldBuildFlag, "v0.1.0", false, false, latestLine, false},
		{"latest is older", oldBuildFlag, "v0.0.5", false, false, latestLine, false},
		{"build from the source", "-X main.version=dev", newTag, false, true, "from the source", false},
		{"other copy", oldBuildFlag, newTag, false, true, "starts at login", true},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			binDir := t.TempDir()
			build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
			build.Args = append(
				build.Args, "-ldflags", scenario.flags, "-o", binDir+"/",
				"../cmd/tgc", "./fakeclaude", fakeServiceDir,
			)

			built, buildErr := build.CombinedOutput()
			home := t.TempDir()
			otherDir := t.TempDir()
			root, rootErr := os.OpenRoot(home)
			binRoot, binRootErr := os.OpenRoot(binDir)
			program, programErr := binRoot.ReadFile("tgc")
			otherRoot, otherRootErr := os.OpenRoot(otherDir)

			err := errors.Join(
				buildErr, rootErr, binRootErr, programErr, otherRootErr,
				otherRoot.WriteFile("tgc", program, 0o700),
				os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
				os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
				root.MkdirAll(".tgc-standin", 0o750),
				root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
			)
			if err != nil {
				t.Fatalf("prepare failed: %v\n%s", err, built)
			}

			releases := newFakeReleases(t, scenario.tag, []byte("new"), scenario.corrupt)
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

			installedBefore, readErr := binRoot.ReadFile("tgc")

			runner := binDir + "/tgc"
			if scenario.copied {
				runner = otherDir + "/tgc"
			}

			update := new(exec.Cmd)
			update.Path = runner
			update.Args = []string{update.Path, verbUpdate}
			update.Env = env

			updateOutput, updateErr := update.CombinedOutput()

			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			after, _ := probe.CombinedOutput()
			installedAfter, afterErr := binRoot.ReadFile("tgc")
			hidden, globErr := filepath.Glob(filepath.Join(binDir, ".tgc.*"))

			got := []any{
				updateErr != nil, strings.Contains(string(updateOutput), scenario.output),
				readErr, afterErr, globErr, len(hidden),
				bytes.Equal(installedBefore, installedAfter), bytes.Equal(before, after),
			}

			want := []any{scenario.fails, true, nil, nil, nil, 0, true, true}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v\nupdate:\n%s\n%s before:\n%s\nafter:\n%s",
					got, want, updateOutput, serviceName, before, after)
			}
		})
	}
}

func TestUpdateRefusesWhileTgcRunsInATerminal(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-ldflags", oldBuildFlag, "-o", binDir+"/",
		"../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	binRoot, binRootErr := os.OpenRoot(binDir)

	err := errors.Join(
		buildErr, rootErr, binRootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	releases := newFakeReleases(t, newTag, []byte("new"), false)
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

	terminal := new(exec.Cmd)
	terminal.Path = binDir + "/tgc"
	terminal.Args = []string{terminal.Path}
	terminal.Env = env

	startErr := terminal.Start()
	if startErr != nil || setupErr != nil || stopErr != nil {
		t.Fatalf("prepare failed: %v, %v, %v\n%s\n%s",
			startErr, setupErr, stopErr, setupOutput, stopOutput)
	}

	t.Cleanup(func() {
		_ = terminal.Process.Signal(syscall.SIGINT)
		_ = terminal.Wait()
	})

	var statusOutput []byte

	for range 100 {
		status := new(exec.Cmd)
		status.Path = binDir + "/tgc"
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		statusOutput, _ = status.CombinedOutput()
		if strings.Contains(string(statusOutput), "runs in a terminal") {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	installedBefore, readErr := binRoot.ReadFile("tgc")

	update := new(exec.Cmd)
	update.Path = binDir + "/tgc"
	update.Args = []string{update.Path, verbUpdate}
	update.Env = env

	updateOutput, updateErr := update.CombinedOutput()

	installedAfter, afterErr := binRoot.ReadFile("tgc")
	hidden, globErr := filepath.Glob(filepath.Join(binDir, ".tgc.*"))

	got := []any{
		updateErr != nil, strings.Contains(string(updateOutput), "tgc runs in a terminal."),
		readErr, afterErr, globErr, len(hidden), bytes.Equal(installedBefore, installedAfter),
	}

	want := []any{true, true, nil, nil, nil, 0, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nupdate:\n%s\nstatus:\n%s", got, want, updateOutput, statusOutput)
	}
}

func TestUpdateGoesBackToTheOldTgcWhenTheNewOneFailsToFinish(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-ldflags", oldBuildFlag, "-o", binDir+"/",
		"../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	binRoot, binRootErr := os.OpenRoot(binDir)

	err := errors.Join(
		buildErr, rootErr, binRootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	failing := "#!/bin/sh\n{ echo \"$#\"; echo \"$1\"; cat; } > \"$HOME/finish.log\"\nexit 1\n"
	releases := newFakeReleases(t, newTag, []byte(failing), false)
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

	installedBefore, readErr := binRoot.ReadFile("tgc")

	update := new(exec.Cmd)
	update.Path = binDir + "/tgc"
	update.Args = []string{update.Path, verbUpdate}
	update.Env = env
	update.Stdin = strings.NewReader("typed\n")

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

	installedAfter, afterErr := binRoot.ReadFile("tgc")
	finishCall, finishErr := root.ReadFile("finish.log")
	hidden, globErr := filepath.Glob(filepath.Join(binDir, ".tgc.*"))

	got := []any{
		updateErr != nil, strings.Contains(string(updateOutput), "runs in the background again."),
		readErr, afterErr, globErr, len(hidden), bytes.Equal(installedBefore, installedAfter),
		strings.Contains(string(after), runningState), finishErr, string(finishCall),
	}

	want := []any{true, true, nil, nil, nil, 0, true, true, nil, "1\nfinish-update\n"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf(
			"results = %v, want %v\nupdate:\n%s\n%s:\n%s", got, want, updateOutput, serviceName, after,
		)
	}
}
