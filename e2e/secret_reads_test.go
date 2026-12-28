//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const readRecordPath = ".tgc-standin/secret-reads"

func TestOnlyTheBackgroundRunReadsTheSecretsOnceEach(t *testing.T) {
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

	removeErr := root.Remove(readRecordPath)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()

	for range 100 {
		log, _ := root.ReadFile(logFilePath)
		if strings.Count(string(log), "tgc runs.") == 2 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	record, recordErr := root.ReadFile(readRecordPath)
	reads := strings.Split(strings.TrimSpace(string(record)), "\n")
	slices.Sort(reads)

	err = errors.Join(removeErr, startErr, statusErr, recordErr)
	if err != nil {
		t.Fatalf("run failed: %v\nstart:\n%s\nstatus:\n%s", err, startOutput, statusOutput)
	}

	want := []string{"run account-session", "run bot-token"}
	if !slices.Equal(reads, want) {
		t.Fatalf("reads = %q, want %q", reads, want)
	}
}

func TestOtherVerbsLookForTheSecretsWithoutAReadOfThem(t *testing.T) {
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

	removeErr := root.Remove(readRecordPath)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}

	verbs := []struct {
		verb  string
		input string
	}{
		{setupVerb, ""},
		{signoutVerb, ""},
		{setupVerb, "hunter2\n"},
		{uninstallVerb, "yes\n\n"},
	}

	var (
		output     strings.Builder
		commandErr error
	)

	for _, step := range verbs {
		command := new(exec.Cmd)
		command.Path = binDir + "/tgc"
		command.Args = []string{command.Path, step.verb}
		command.Env = env
		command.Stdin = strings.NewReader(step.input)

		stepOutput, stepErr := command.CombinedOutput()
		commandErr = errors.Join(commandErr, stepErr)

		output.Write(stepOutput)
	}

	record, recordErr := root.ReadFile(readRecordPath)
	if errors.Is(recordErr, os.ErrNotExist) {
		recordErr = nil
	}

	reads := slices.DeleteFunc(strings.Split(string(record), "\n"), func(line string) bool {
		return line == "" || strings.HasPrefix(line, "run ")
	})

	err = errors.Join(removeErr, commandErr, recordErr)
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, output.String())
	}

	slices.Sort(reads)

	want := []string{
		"setup account-session", "signout account-session", "uninstall account-session",
	}
	if !slices.Equal(reads, want) {
		t.Fatalf("reads = %q, want %q\n%s", reads, want, output.String())
	}
}
