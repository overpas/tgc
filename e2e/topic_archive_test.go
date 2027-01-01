//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestArchivedDeskSessionLosesItsTopicAndGetsANewOneWhenItRunsAgain(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	root, rootErr := os.OpenRoot(home)
	pid := strconv.Itoa(os.Getpid())
	folder := regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(project, "-")
	livePath := ".claude/sessions/" + pid + ".json"
	live := []byte(`{"pid":` + pid + `,"sessionId":"s1","cwd":"` + project + `",` +
		`"kind":"interactive","entrypoint":"claude-desktop","name":"Archived desk","nameSource":"user",` +
		`"hostSessionId":"local_y","status":"idle"}`)

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.MkdirAll(".claude/projects/"+folder+"/s1", 0o750),
		root.WriteFile(".claude/projects/"+folder+"/s1.jsonl", []byte("{}\n"), 0o600),
		root.WriteFile(livePath, live, 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot := newFakeBotAPI()

	defer bot.Close()

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
	)

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == followedLine
	})

	for range 500 {
		_, statErr := root.Stat(hookSocketPath)
		if statErr == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	end := new(exec.Cmd)
	end.Path = binDir + "/tgc"
	end.Args = []string{end.Path, hookVerb}
	end.Env = tgc.Env
	end.Stdin = strings.NewReader(`{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"` +
		project + `","reason":"other"}`)

	endErr := end.Run()

	bot.WaitCall(t, "closeForumTopic", func(call fakeCall) bool {
		return call.Thread() == deskThreadID
	})

	err = errors.Join(
		endErr, root.Remove(livePath),
		root.WriteFile(
			".claude/projects/"+folder+"/s1/archived.json",
			[]byte(`{"archived":true,"at":"`+time.Now().UTC().Format(time.RFC3339Nano)+`"}`), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	bot.WaitCall(t, methodDelete, func(call fakeCall) bool {
		return call.Thread() == deskThreadID
	})

	forgotten := false

	for range 500 {
		data, readErr := root.ReadFile(statePath)
		if readErr == nil && !strings.Contains(string(data), `"local_y"`) {
			forgotten = true

			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if !forgotten {
		t.Fatal("the state file still holds the session")
	}

	err = root.WriteFile(livePath, live, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	for range 750 {
		if len(bot.Calls("createForumTopic")) == 2 {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("topics = %d, want a new topic", len(bot.Calls("createForumTopic")))
}
