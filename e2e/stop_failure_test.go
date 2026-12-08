//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStopUnloadsTgcWhenTheCheckOfLaunchctlFails(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", "./fakelaunchctl",
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/fakelaunchctl", binDir+"/launchctl"),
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

	target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchLabel

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"TGC_STANDIN_LAUNCHCTL="+binDir+"/launchctl", "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		bootout := new(exec.Cmd)
		bootout.Path = binDir + "/launchctl"
		bootout.Args = []string{bootout.Path, verbBootout, target}
		bootout.Env = env

		_ = bootout.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/launchctl"
			probe.Args = []string{probe.Path, verbPrint, target}
			probe.Env = env

			if probe.Run() != nil {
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

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, verbStop}

	stop.Env = append(slices.Clone(env), "FAKELAUNCHCTL_REFUSE=print")

	stopOutput, stopErr := stop.CombinedOutput()

	code := 0

	for range 100 {
		after := new(exec.Cmd)
		after.Path = binDir + "/launchctl"
		after.Args = []string{after.Path, verbPrint, target}
		after.Env = env

		_, afterErr := after.CombinedOutput()
		code = 0

		exit, isExit := errors.AsType[*exec.ExitError](afterErr)
		if isExit {
			code = exit.ExitCode()
		}

		if code == 113 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	got := []any{stopErr, code, strings.Contains(string(stopOutput), "tgc is stopped.")}

	want := []any{nil, 113, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstop:\n%s", got, want, stopOutput)
	}
}

func TestStopNamesSystemSettingsWhenLaunchctlRefusesTheUnload(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", "./fakelaunchctl",
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/fakelaunchctl", binDir+"/launchctl"),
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

	target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchLabel

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"TGC_STANDIN_LAUNCHCTL="+binDir+"/launchctl", "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		bootout := new(exec.Cmd)
		bootout.Path = binDir + "/launchctl"
		bootout.Args = []string{bootout.Path, verbBootout, target}
		bootout.Env = env

		_ = bootout.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/launchctl"
			probe.Args = []string{probe.Path, verbPrint, target}
			probe.Env = env

			if probe.Run() != nil {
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

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, verbStop}

	stop.Env = append(slices.Clone(env), "FAKELAUNCHCTL_REFUSE=bootout")

	stopOutput, stopErr := stop.CombinedOutput()

	after := new(exec.Cmd)
	after.Path = binDir + "/launchctl"
	after.Args = []string{after.Path, verbPrint, target}
	after.Env = env

	afterOutput, afterErr := after.CombinedOutput()
	code := 0

	exit, isExit := errors.AsType[*exec.ExitError](afterErr)
	if isExit {
		code = exit.ExitCode()
	}

	got := []any{
		stopErr != nil, code, strings.Contains(string(afterOutput), "state = running"),
		strings.Contains(string(stopOutput), "System Settings (General, Login Items & Extensions)"),
	}

	want := []any{true, 0, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstop:\n%s", got, want, stopOutput)
	}
}
