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

func TestSetupRefreshesTheAddOnOfAnEarlierSetupAndKeepsOneCopy(t *testing.T) {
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
	)
	if err != nil {
		t.Fatal(err)
	}

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
	})

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, setupVerb}
	first.Env = env
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()

	versions := ".claude/plugins/cache/tgc-local/tgc"
	earlier := versions + "/0.0.1"

	var state map[string]any

	stateData, stateErr := root.ReadFile("claude.log.plugins")
	unmarshalErr := json.Unmarshal(stateData, &state)

	state["pluginVersion"] = "0.0.1"
	state["pluginPath"] = filepath.Join(home, earlier)

	changed, marshalErr := json.Marshal(state)

	err = errors.Join(
		firstErr, stateErr, unmarshalErr, marshalErr,
		os.RemoveAll(filepath.Join(home, versions)),
		root.MkdirAll(earlier+"/hooks", 0o750),
		root.WriteFile(earlier+"/hooks/register.ts", []byte("old module"), 0o600),
		root.WriteFile("claude.log.plugins", changed, 0o600),
	)
	if err != nil {
		t.Fatalf("earlier setup failed: %v\n%s", err, firstOutput)
	}

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path, setupVerb}
	second.Env = env
	second.Stdin = strings.NewReader("hunter2\n")

	secondOutput, secondErr := second.CombinedOutput()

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

	copies, copiesErr := os.ReadDir(filepath.Join(home, versions))

	var module []byte

	if len(copies) == 1 {
		module, _ = root.ReadFile(filepath.Join(versions, copies[0].Name(), "hooks/register.ts"))
	}

	addOn := filepath.Join(home, "Library/Application Support/tgc/addon")
	want := []string{
		"marketplace add " + addOn,
		"install tgc@tgc-local --scope user",
		"marketplace update tgc-local",
		"update tgc@tgc-local --scope user",
	}

	if errors.Join(secondErr, logErr, copiesErr) != nil || !reflect.DeepEqual(calls, want) ||
		len(copies) != 1 || copies[0].Name() == "0.0.1" ||
		!strings.Contains(string(module), "send_file") {
		t.Fatalf(
			"calls = %q, want %q, copies = %v (%v)\n%s", calls, want, copies, copiesErr, secondOutput,
		)
	}
}
