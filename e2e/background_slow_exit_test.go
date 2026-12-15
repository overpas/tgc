//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSetupSignOutAndUninstallWaitForTgcInTheBackgroundThatIsSlowToExit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		verb  string
		input string
		done  string
		fails bool
	}{
		{"setup", setupVerb, "", setupDone, false},
		{"signout", signoutVerb, "", "Signed out.", false},
		{"uninstall", uninstallVerb, "yes\ndelete\n", "tgc is uninstalled.", false},
		{"signout that fails", signoutVerb, "", "tgc runs in the background again.", true},
		{
			"uninstall that fails", uninstallVerb, "yes\ndelete\n",
			"tgc runs in the background again.", true,
		},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			binDir := t.TempDir()
			build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
			build.Args = append(
				build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
			)

			built, buildErr := build.CombinedOutput()
			home := t.TempDir()
			root, rootErr := os.OpenRoot(home)
			project, absErr := filepath.Abs("tmp-project-slowexit-" + scenario.name)

			err := errors.Join(
				buildErr, rootErr, absErr,
				os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
				os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
				os.Mkdir(project, 0o750),
				root.MkdirAll(".tgc-standin", 0o750),
				root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
				root.MkdirAll(".claude/projects/p", 0o750),
				root.WriteFile(
					".claude/projects/p/a.jsonl",
					[]byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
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
				slowExitEnv+"=2s",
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

			first := new(exec.Cmd)
			first.Path = binDir + "/tgc"
			first.Args = []string{first.Path, setupVerb}
			first.Env = env
			first.Stdin = strings.NewReader("hunter2\n")

			firstOutput, firstErr := first.CombinedOutput()
			if firstErr != nil {
				t.Fatalf("setup failed: %v\n%s", firstErr, firstOutput)
			}

			secondEnv := env

			if scenario.fails {
				breakErr := root.WriteFile(accountPath, []byte("not json"), 0o600)
				if breakErr != nil {
					t.Fatalf("break the account failed: %v", breakErr)
				}

				secondEnv = slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
					return strings.HasPrefix(entry, "TGC_API_ID=") ||
						strings.HasPrefix(entry, "TGC_API_HASH=")
				})
			}

			second := new(exec.Cmd)
			second.Path = binDir + "/tgc"
			second.Args = []string{second.Path, scenario.verb}
			second.Env = secondEnv
			second.Stdin = strings.NewReader(scenario.input)

			output, runErr := second.CombinedOutput()
			if (runErr != nil) != scenario.fails || strings.Contains(string(output), "runs in a terminal") ||
				!strings.Contains(string(output), scenario.done) {
				t.Fatalf("%s = %v, want failure %v and %q after the wait for tgc to exit:\n%s",
					scenario.verb, runErr, scenario.fails, scenario.done, output)
			}
		})
	}
}

func TestCtrlCDuringTheWaitForTgcInTheBackgroundStartsItAgain(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-slowexit-sigint")

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl",
			[]byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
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
		slowExitEnv+"=4s",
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

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, setupVerb}
	first.Env = env
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()
	if firstErr != nil {
		t.Fatalf("setup failed: %v\n%s", firstErr, firstOutput)
	}

	var output bytes.Buffer

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = env
	signout.Stdin = strings.NewReader("")
	signout.Stdout = &output
	signout.Stderr = &output

	startErr := signout.Start()
	if startErr != nil {
		t.Fatalf("start signout failed: %v", startErr)
	}

	time.Sleep(time.Second)

	interruptErr := signout.Process.Signal(os.Interrupt)
	waitErr := signout.Wait()

	if interruptErr != nil || waitErr == nil ||
		!strings.Contains(output.String(), "so that it can start again") ||
		!strings.Contains(output.String(), "tgc runs in the background again.") ||
		strings.Contains(output.String(), "Stop tgc first") {
		t.Fatalf(
			"signout = %v, %v, want the wait notice, no refusal and tgc running again:\n%s",
			interruptErr, waitErr, output.String(),
		)
	}
}

func TestStopWaitsForTgcInTheBackgroundThatIsSlowToExitSoStartWorksAtOnce(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-slowexit-stop")

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl",
			[]byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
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
		slowExitEnv+"=4s",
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

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, setupVerb}
	first.Env = env
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()
	if firstErr != nil {
		t.Fatalf("setup failed: %v\n%s", firstErr, firstOutput)
	}

	stop := new(exec.Cmd)
	stop.Path = binDir + "/tgc"
	stop.Args = []string{stop.Path, verbStop}
	stop.Env = env

	stopOutput, stopErr := stop.CombinedOutput()

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, "start"}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()
	if stopErr != nil || startErr != nil {
		t.Fatalf("stop, start = %v, %v, want both to succeed:\n%s\n%s",
			stopErr, startErr, stopOutput, startOutput)
	}
}

func TestStartWhileTgcRunsInTheBackgroundWaitsForItToExitAndRunsItAgain(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-slowexit-start")

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl",
			[]byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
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
		slowExitEnv+"=4s",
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

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, setupVerb}
	first.Env = env
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()
	if firstErr != nil {
		t.Fatalf("setup failed: %v\n%s", firstErr, firstOutput)
	}

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, "start"}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()

	var (
		probeOutput []byte
		probeErr    error
	)

	for range 50 {
		probe := new(exec.Cmd)
		probe.Path = binDir + "/" + serviceName
		probe.Args = []string{probe.Path, inspectVerb, target}
		probe.Env = env

		probeOutput, probeErr = probe.CombinedOutput()
		if probeErr == nil && strings.Contains(string(probeOutput), runningText) {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	if startErr != nil || probeErr != nil ||
		!strings.Contains(string(probeOutput), runningText) {
		t.Fatalf("start, print = %v, %v, want tgc to run after start:\n%s\n%s",
			startErr, probeErr, startOutput, probeOutput)
	}

	if !strings.Contains(string(startOutput), "Waiting for tgc in the background to stop.") {
		t.Fatalf("start output = %q, want it to say that tgc waits for the stop", startOutput)
	}
}
