//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	spokenByStandin = "hello from my voice"
	voiceFileID     = "voice-1"
	voiceWord       = "voice"
	heardByStandin  = noticeOpen + "Heard: " + spokenByStandin + noticeClose
)

func TestVoiceMessageBecomesAPromptAndGetsAVoiceAnswerUntilTheOwnerTurnsItOff(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))
	speech, speechErr := filepath.Abs("testdata/speech")

	err := errors.Join(
		buildErr, homeErr, absErr, speechErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Symlink(speech, binDir+"/whisper-cli"), os.Symlink(speech, binDir+"/afconvert"),
		os.Symlink(speech, binDir+"/ffmpeg"), os.Symlink(speech, binDir+"/say"),
		os.Symlink(speech, binDir+"/espeak-ng"), os.Symlink(speech, binDir+"/brew"),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	models := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/ggml-small.bin") {
			_, _ = io.WriteString(res, "tgc stand-in speech model\n")

			return
		}

		_, _ = io.WriteString(res, "tgc stand-in speech detector\n")
	}))

	t.Cleanup(models.Close)

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
		"TGC_STANDIN_SPEECH_MODELS=" + models.URL,
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\ny\n")

	setupOutput, setupErr := setup.CombinedOutput()

	change := new(exec.Cmd)
	change.Path = binDir + "/tgc"
	change.Args = []string{change.Path, settingsVerb, "voice-answers", "on"}
	change.Env = env

	changeOutput, changeErr := change.CombinedOutput()

	if errors.Join(setupErr, changeErr) != nil ||
		!strings.Contains(string(setupOutput), "Voice messages are on.") {
		t.Fatalf("setup %v\n%s\nsettings %v\n%s", setupErr, setupOutput, changeErr, changeOutput)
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

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.ServeFile(voiceFileID, []byte("opus bytes"))
	bot.SayFile(group, filesThread, ownerID, photoMessage, "", voiceWord, map[string]any{
		keyFileID: voiceFileID, keyFileSize: 10,
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == filesThread && call.Text() == heardByStandin
	})

	answered := bot.WaitCall(t, "sendVoice", func(fakeCall) bool { return true })
	data, readErr := root.ReadFile("claude.log")

	turnOff := new(exec.Cmd)
	turnOff.Path = binDir + "/tgc"
	turnOff.Args = []string{turnOff.Path, voiceWord, "off"}
	turnOff.Env = env

	offOutput, offErr := turnOff.CombinedOutput()

	bot.SayFile(group, filesThread, ownerID, photoMessage+1, "", voiceWord, map[string]any{
		keyFileID: voiceFileID, keyFileSize: 10,
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+
			"Voice messages are not turned on. Run tgc voice on, on the computer."+noticeClose
	})

	if errors.Join(readErr, offErr) != nil || answered.Thread() != filesThread ||
		!strings.Contains(string(data), `"text":"`+spokenByStandin+`"`) {
		t.Fatalf("voice %+v, log %s, voice off %v %s", answered.Params, data, offErr, offOutput)
	}
}

func TestVoiceMessageReachesTheDeskSessionAsWords(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))
	speech, speechErr := filepath.Abs("testdata/speech")

	err := errors.Join(
		buildErr, homeErr, absErr, speechErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Symlink(speech, binDir+"/whisper-cli"), os.Symlink(speech, binDir+"/afconvert"),
		os.Symlink(speech, binDir+"/ffmpeg"), os.Symlink(speech, binDir+"/brew"),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	models := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/ggml-small.bin") {
			_, _ = io.WriteString(res, "tgc stand-in speech model\n")

			return
		}

		_, _ = io.WriteString(res, "tgc stand-in speech detector\n")
	}))

	t.Cleanup(models.Close)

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
		"TGC_STANDIN_SPEECH_MODELS=" + models.URL,
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\ny\n")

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

	reportErr := mod.report(t.Context(), conversation, probe.ID, probe.Text == phonePromptText)

	go func() {
		got, _ := mod.next(t.Context(), conversation)

		takes <- got
	}()

	bot.ServeFile(voiceFileID, []byte("opus bytes"))
	bot.SayFile(group, deskThreadID, ownerID, phoneMessageID+1, "", voiceWord, map[string]any{
		keyFileID: voiceFileID, keyFileSize: 10,
	})

	var got modPrompt

	select {
	case got = <-takes:
	case <-time.After(20 * time.Second):
		t.Fatal("the words never reached the add-on")
	}

	bot.WaitCall(t, methodSend, func(call fakeCall) bool { return call.Text() == heardByStandin })

	if errors.Join(hookErr, reportErr) != nil || got.Text != spokenByStandin {
		t.Fatalf("errors = %v %v, taken = %q, want %q", hookErr, reportErr, got.Text, spokenByStandin)
	}
}

func TestAFailedModelDownloadLeavesTheSetupCompleteUntilTheOwnerTriesAgain(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	speech, speechErr := filepath.Abs("testdata/speech")

	err := errors.Join(
		buildErr, homeErr, speechErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Symlink(speech, binDir+"/whisper-cli"), os.Symlink(speech, binDir+"/afconvert"),
		os.Symlink(speech, binDir+"/ffmpeg"), os.Symlink(speech, binDir+"/brew"),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })

	var repaired atomic.Bool

	models := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		switch {
		case !repaired.Load():
			_, _ = io.WriteString(res, "not the model")
		case strings.HasSuffix(req.URL.Path, "/ggml-small.bin"):
			_, _ = io.WriteString(res, "tgc stand-in speech model\n")
		default:
			_, _ = io.WriteString(res, "tgc stand-in speech detector\n")
		}
	}))

	t.Cleanup(models.Close)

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
		"TGC_STANDIN_SPEECH_MODELS=" + models.URL,
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\ny\n")

	setupOutput, setupErr := setup.CombinedOutput()

	check := new(exec.Cmd)
	check.Path = binDir + "/tgc"
	check.Args = []string{check.Path, voiceWord}
	check.Env = env

	checkOutput, checkErr := check.CombinedOutput()

	repaired.Store(true)

	turnOn := new(exec.Cmd)
	turnOn.Path = binDir + "/tgc"
	turnOn.Args = []string{turnOn.Path, voiceWord, "on"}
	turnOn.Env = env

	onOutput, onErr := turnOn.CombinedOutput()

	again := new(exec.Cmd)
	again.Path = binDir + "/tgc"
	again.Args = []string{again.Path, voiceWord, "on"}
	again.Env = env

	againOutput, againErr := again.CombinedOutput()

	if errors.Join(setupErr, checkErr, onErr, againErr) != nil ||
		!strings.Contains(string(setupOutput), "Run tgc voice on to try again.") ||
		!strings.Contains(string(checkOutput), "Voice messages are off.") ||
		!strings.Contains(string(onOutput), "Voice messages are on.") ||
		string(againOutput) != "Voice messages are on.\n" {
		t.Fatalf("setup %v\n%s\nvoice %v\n%s\non %v\n%s\nagain %v\n%s", setupErr, setupOutput,
			checkErr, checkOutput, onErr, onOutput, againErr, againOutput)
	}
}
