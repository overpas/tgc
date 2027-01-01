//go:build e2e

package e2e_test

import (
	"crypto/rand"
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

func TestASessionAtTheDeskListsRunsAndClearsFromItsTopic(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"))
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	root, rootErr := os.OpenRoot(home)
	pid := strconv.Itoa(os.Getpid())
	record := `{"pid":` + pid + `,"sessionId":"s1","cwd":"` + project + `","kind":"interactive",` +
		`"entrypoint":"cli","name":"Desk work","nameSource":"user"}`

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.WriteFile(".claude/sessions/"+pid+".json", []byte(record), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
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

	bot := newFakeBotAPI()

	defer bot.Close()

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}
	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	for range 500 {
		_, socketErr := root.Stat(promptSocketPath)
		if socketErr == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	prompt := new(exec.Cmd)
	prompt.Path = binDir + "/tgc"
	prompt.Args = []string{prompt.Path, hookVerb}
	prompt.Env = tgc.Env
	prompt.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s1",` +
		`"cwd":"` + project + `","prompt":"` + deskPromptText + `"}`)

	hookErr := prompt.Run()

	bot.WaitCall(t, "createForumTopic", func(call fakeCall) bool {
		name, _ := call.Params["name"].(string)

		return name == deskTopicName
	})

	group := bot.Calls("createForumTopic")[0].Chat()
	mod := modSocket{path: filepath.Join(home, promptSocketPath)}
	takes := make(chan modPrompt, 1)

	go func() {
		_ = mod.send(t.Context(), "/commands", `{"session":"s1","commands":[`+
			`{"name":"deploy","description":"Ships","source":"user"},`+
			`{"name":"config","description":"Settings","source":"builtin"},`+
			`{"name":"clear","description":"Fresh","source":"builtin"}]}`)
	}()

	go func() {
		got, _ := mod.next(t.Context(), "s1")

		takes <- got
	}()

	for range 100 {
		bot.Say(group, deskThreadID, ownerID, "/commands")
		time.Sleep(200 * time.Millisecond)

		if slices.ContainsFunc(bot.Calls(methodSend), func(call fakeCall) bool {
			return strings.HasPrefix(call.Text(), "Skills\n")
		}) {
			break
		}
	}

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Skills\n")
	})

	bot.Say(group, deskThreadID, ownerID, "/config")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+
			"/config works only at the desk, because it can open a window there."+noticeClose
	})

	bot.Say(group, deskThreadID, ownerID, "/deploy prod")

	skill := <-takes
	reportErr := mod.send(t.Context(), "/result",
		`{"session":"s1","id":"`+skill.ID+`","entered":true,"text":"Deployed.","sessionNow":"s1"}`)

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == "Deployed."
	})

	go func() {
		got, _ := mod.next(t.Context(), "s1")

		takes <- got
	}()

	bot.Say(group, deskThreadID, ownerID, "/clear")

	cleared := <-takes
	writeErr := root.WriteFile(
		".claude/sessions/"+pid+".json", []byte(strings.Replace(record, `"s1"`, `"s2"`, 1)), 0o600,
	)

	end := new(exec.Cmd)
	end.Path = binDir + "/tgc"
	end.Args = []string{end.Path, hookVerb}
	end.Env = tgc.Env
	end.Stdin = strings.NewReader(`{"hook_event_name":"SessionEnd","session_id":"s1",` +
		`"cwd":"` + project + `","reason":"clear"}`)

	endErr := end.Run()
	clearErr := mod.send(t.Context(), "/result",
		`{"session":"s1","id":"`+cleared.ID+`","entered":true,"sessionNow":"s2"}`)

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == deskThreadID && call.Text() == noticeOpen+
			"Claude started fresh. It no longer knows the earlier conversation."+noticeClose
	})

	go func() {
		got, _ := mod.next(t.Context(), "s2")

		takes <- got
	}()

	var next modPrompt

	for range 50 {
		bot.Say(group, deskThreadID, ownerID, phonePromptText)

		select {
		case next = <-takes:
		case <-time.After(2 * time.Second):
			continue
		}

		break
	}

	got := []any{
		errors.Join(hookErr, reportErr, writeErr, endErr, clearErr),
		skill.Command, skill.Args, cleared.Command, next.Text,
		len(bot.Calls("closeForumTopic")), len(bot.Calls("createForumTopic")),
	}
	want := []any{nil, "deploy", "prod", "clear", phonePromptText, 0, 1}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}
