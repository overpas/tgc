//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStatusShowsNoOldStartTimeWhileTgcStartsAgainAfterAKill(t *testing.T) {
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

	for range 250 {
		log, _ := root.ReadFile(logFilePath)
		if strings.Contains(string(log), "tgc runs.") {
			break
		}

		time.Sleep(40 * time.Millisecond)
	}

	pidPattern := regexp.MustCompile(pidPattern)
	firstPrint := new(exec.Cmd)
	firstPrint.Path = binDir + "/" + serviceName
	firstPrint.Args = []string{firstPrint.Path, inspectVerb, serviceTarget}
	firstPrint.Env = env

	firstOutput, firstErr := firstPrint.CombinedOutput()
	firstPid := slices.Concat(pidPattern.FindStringSubmatch(string(firstOutput)), []string{"", ""})[1]

	killedPid, convErr := strconv.Atoi(firstPid)

	err = errors.Join(firstErr, convErr)
	if err != nil || killedPid <= 0 {
		t.Fatalf("no process of the background run: %v\n%s", err, firstOutput)
	}

	moved := binDir + "/tgc-moved"
	release := binDir + "/release"
	script := "#!/bin/sh\nwhile [ ! -e '" + release + "' ]; do sleep 0.05; done\n" +
		"exec '" + moved + "'\n"
	renameErr := os.Rename(binDir+"/tgc", moved)
	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", binDir+"/tgc")

	err = errors.Join(
		renameErr,
		os.WriteFile(binDir+"/tgc", []byte(script), 0o600),
		chmod.Run(),
		root.WriteFile(
			tgcFolderPath+"/run.json", []byte(`{"startedAt":"2020-01-02T03:04:00Z"}`), 0o600,
		),
		syscall.Kill(killedPid, syscall.SIGKILL),
	)
	if err != nil {
		t.Fatalf("prepare the held restart failed: %v", err)
	}

	oldPids := []string{"", "0", firstPid}
	newPid := ""

	for range 300 {
		printed := new(exec.Cmd)
		printed.Path = binDir + "/" + serviceName
		printed.Args = []string{printed.Path, inspectVerb, serviceTarget}
		printed.Env = env

		printOutput, _ := printed.CombinedOutput()

		newPid = slices.Concat(pidPattern.FindStringSubmatch(string(printOutput)), []string{"", ""})[1]
		if !slices.Contains(oldPids, newPid) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	if slices.Contains(oldPids, newPid) {
		t.Fatalf("process after the kill = %q, want a new one, not %q", newPid, firstPid)
	}

	held := new(exec.Cmd)
	held.Path = moved
	held.Args = []string{held.Path, verbStatus}
	held.Env = env

	heldOutput, heldErr := held.CombinedOutput()
	if heldErr != nil {
		t.Fatalf("status failed: %v\n%s", heldErr, heldOutput)
	}

	heldLine, _, _ := strings.Cut(string(heldOutput), "\n")
	if heldLine != "tgc runs in the background." {
		t.Fatalf("status before the new run records its start = %q, want no start time", heldLine)
	}

	err = os.WriteFile(release, nil, 0o600)
	if err != nil {
		t.Fatalf("release the held restart failed: %v", err)
	}

	var releasedLine string

	for range 250 {
		status := new(exec.Cmd)
		status.Path = moved
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		output, _ := status.CombinedOutput()

		releasedLine, _, _ = strings.Cut(string(output), "\n")
		if strings.Contains(releasedLine, "tgc runs in the background since") &&
			!strings.Contains(releasedLine, "2020-01-02") {
			return
		}

		time.Sleep(40 * time.Millisecond)
	}

	t.Fatalf("status after the new run records its start = %q, want its start time", releasedLine)
}
