//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDeskDocumentFromThePhoneReachesTheDeskSessionThroughTheAddOn(t *testing.T) {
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

	err = errors.Join(
		rootErr, os.MkdirAll(filepath.Join(project, ".git"), 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/sessions", 0o750),
		root.WriteFile(
			".claude/sessions/"+pid+".json",
			[]byte(`{"pid":`+pid+`,"sessionId":"s1","cwd":"`+project+`","kind":"interactive",`+
				`"entrypoint":"claude-desktop","name":"Desk work","nameSource":"user",`+
				`"hostSessionId":"local_x"}`), 0o600,
		),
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
		_, hookErr := root.Stat(hookSocketPath)
		_, promptErr := root.Stat(promptSocketPath)

		if hookErr == nil && promptErr == nil {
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
	conversation := strings.TrimPrefix("local_s1", "local_")
	takes := make(chan modPrompt, 1)

	go func() {
		got, _ := mod.next(t.Context(), conversation)

		takes <- got
	}()

	var probe modPrompt

	for range 100 {
		bot.SayWithID(group, deskThreadID, ownerID, phoneMessageID, phonePromptText)

		select {
		case probe = <-takes:
		case <-time.After(2 * time.Second):
			continue
		}

		break
	}

	reportErr := mod.report(t.Context(), conversation, probe.ID, true)

	go func() {
		got, _ := mod.next(t.Context(), conversation)

		takes <- got
	}()

	bot.ServeFile("doc-1", []byte("report body"))
	bot.SayFile(group, deskThreadID, ownerID, phoneMessageID+1, "check it", "document", map[string]any{
		keyFileID: "doc-1", "file_name": "report.txt", keyFileSize: 11,
	})

	var got modPrompt

	select {
	case got = <-takes:
	case <-time.After(20 * time.Second):
		t.Fatal("the file never reached the add-on")
	}

	topicFolder := strconv.Itoa(group) + "_" + strconv.Itoa(deskThreadID)
	saved := filepath.Join(project, ".tgc-files", topicFolder, "report.txt")

	tree, treeErr := os.OpenRoot(project)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	content, contentErr := tree.ReadFile(".tgc-files/" + topicFolder + "/report.txt")

	want := "check it\n[File from Telegram: " + saved + "]"

	if errors.Join(hookErr, reportErr, contentErr) != nil || got.Text != want ||
		string(content) != "report body" {
		t.Fatalf("errors = %v %v %v, taken = %q, want %q, file %q",
			hookErr, reportErr, contentErr, got.Text, want, content)
	}
}
