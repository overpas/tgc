//go:build e2e

package e2e_test

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	reloadSentence = "Sessions that are open now take messages from Telegram after " +
		"/reload-plugins at the desk or a new start of the session."
	addOnCachePath = ".claude/plugins/cache/tgc-local"
)

func TestSetupRegistersTheAddOnAndUninstallRemovesIt(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)

	err := errors.Join(buildErr, homeErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"))
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(addOnCachePath+"/tgc", 0o750),
	)
	if err != nil {
		t.Fatal(err)
	}

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"TGC_STANDIN_CLAUDE=" + binDir + "/claude", "FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
	})

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, setupVerb}
	first.Env = env
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path, setupVerb}
	second.Env = env
	second.Stdin = strings.NewReader("hunter2\n")

	secondOutput, secondErr := second.CombinedOutput()

	addOn := filepath.Join(home, "Library/Application Support/tgc/addon")

	_, pluginErr := root.Stat("Library/Application Support/tgc/addon/tgc/hooks/register.ts")

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\n\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()

	logData, logErr := root.ReadFile("claude.log")

	var calls []string

	scanner := bufio.NewScanner(bytes.NewReader(logData))
	for scanner.Scan() {
		var entry claudeEntry

		if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.Event != "plugin" {
			continue
		}

		line := strings.Join(entry.Args, " ")
		if !strings.HasSuffix(line, "--json") {
			calls = append(calls, line)
		}
	}

	_, cacheErr := root.Stat(addOnCachePath)

	want := []string{
		"marketplace add " + addOn,
		"install tgc@tgc-local --scope user",
		"uninstall tgc@tgc-local --scope user",
		"marketplace remove tgc-local",
	}

	if errors.Join(firstErr, secondErr, pluginErr, uninstallErr, logErr) != nil ||
		!strings.Contains(string(firstOutput), reloadSentence) ||
		!strings.Contains(string(secondOutput), reloadSentence) ||
		!strings.Contains(string(uninstallOutput), "the add-on of tgc in Claude Code") ||
		!reflect.DeepEqual(calls, want) ||
		!errors.Is(cacheErr, os.ErrNotExist) {
		t.Fatalf(
			"calls = %q, want %q, cache = %v\nsetup:\n%s\nuninstall:\n%s",
			calls, want, cacheErr, firstOutput, uninstallOutput,
		)
	}
}
