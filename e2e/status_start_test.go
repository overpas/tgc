//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatusShowsNoOldStartTimeWhileTheNewRunStarts(t *testing.T) {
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

	runPath := tgcFolderPath + "/run.json"

	for range 250 {
		_, err = root.Stat(runPath)
		if err == nil {
			break
		}

		time.Sleep(40 * time.Millisecond)
	}

	if err != nil {
		t.Fatalf("the background run wrote no run file: %v", err)
	}

	moved := binDir + "/tgc-moved"
	renameErr := os.Rename(binDir+"/tgc", moved)

	stop := new(exec.Cmd)
	stop.Path = moved
	stop.Args = []string{stop.Path, verbStop}
	stop.Env = env

	stopOutput, stopErr := stop.CombinedOutput()

	release := binDir + "/release"
	script := "#!/bin/sh\nwhile [ ! -e '" + release + "' ]; do sleep 0.05; done\n" +
		"exec '" + moved + "'\n"
	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", binDir+"/tgc")

	err = errors.Join(
		renameErr, stopErr,
		os.WriteFile(binDir+"/tgc", []byte(script), 0o600),
		chmod.Run(),
		root.WriteFile(runPath, []byte(`{"startedAt":"2020-01-02T03:04:00Z"}`), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare the held start failed: %v\n%s", err, stopOutput)
	}

	start := new(exec.Cmd)
	start.Path = moved
	start.Args = []string{start.Path, verbStart}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()
	if startErr != nil {
		t.Fatalf("start failed: %v\n%s", startErr, startOutput)
	}

	var heldLine string

	for range 250 {
		status := new(exec.Cmd)
		status.Path = moved
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		output, statusErr := status.CombinedOutput()
		if statusErr != nil {
			t.Fatalf("status failed: %v\n%s", statusErr, output)
		}

		heldLine, _, _ = strings.Cut(string(output), "\n")
		if strings.HasPrefix(heldLine, "tgc runs in the background") {
			break
		}

		time.Sleep(40 * time.Millisecond)
	}

	if heldLine != "tgc runs in the background." {
		t.Fatalf("status before the new run records its start = %q, want no start time", heldLine)
	}

	err = os.WriteFile(release, nil, 0o600)
	if err != nil {
		t.Fatalf("release the held start failed: %v", err)
	}

	var releasedLine string

	for range 250 {
		status := new(exec.Cmd)
		status.Path = moved
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		output, statusErr := status.CombinedOutput()
		if statusErr != nil {
			t.Fatalf("status failed: %v\n%s", statusErr, output)
		}

		releasedLine, _, _ = strings.Cut(string(output), "\n")
		if strings.Contains(releasedLine, "tgc runs in the background since") &&
			!strings.Contains(releasedLine, "2020-01-02") {
			return
		}

		time.Sleep(40 * time.Millisecond)
	}

	t.Fatalf("status after the new run records its start = %q, want its start time", releasedLine)
}
