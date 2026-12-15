//go:build e2e

package e2e_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	methodReact     = "setMessageReaction"
	keyReaction     = "reaction"
	reactionEyes    = "[map[emoji:👀 type:emoji]]"
	reactionCleared = "[]"
)

func TestWaitingMessagesGetTheEyesThatGoAwayWhenTheirTurnStarts(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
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

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	bot := newFakeBotAPI()
	defer bot.Close()

	outFile, err := root.Create("out.txt")
	if err != nil {
		t.Fatal(err)
	}

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	tgc.Stdout = outFile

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

	bot.SayWithID(group, 501, ownerID, 11, "slow first")
	bot.SayWithID(group, 501, ownerID, 12, "second turn")
	bot.SayWithID(group, 501, ownerID, 13, "third turn")

	bot.WaitCall(t, methodReact, func(call fakeCall) bool {
		return call.Params[keyMessageID] == float64(12) &&
			fmt.Sprint(call.Params[keyReaction]) == reactionEyes
	})
	bot.WaitCall(t, methodReact, func(call fakeCall) bool {
		return call.Params[keyMessageID] == float64(13) &&
			fmt.Sprint(call.Params[keyReaction]) == reactionEyes
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == "You said: third turn"
	})

	answers, cleared, progressAt := orderOfCalls(bot)

	if answers["You said: second turn"] < answers["You said: slow first"] ||
		answers["You said: third turn"] < answers["You said: second turn"] ||
		cleared[12] == 0 || cleared[12] > answers["You said: second turn"] ||
		cleared[13] == 0 || cleared[13] > answers["You said: third turn"] ||
		progressAt < cleared[12] {
		t.Fatalf("answers at %v, eyes cleared at %v, progress of the second turn at %d, want the "+
			"turns in order and the eyes of a message gone before the progress of its turn",
			answers, cleared, progressAt)
	}
}

func orderOfCalls(bot *fakeBotAPI) (map[string]int, map[float64]int, int) {
	answers := map[string]int{}
	cleared := map[float64]int{}
	progressAt, progresses := -1, 0

	for index, call := range bot.Sequence() {
		switch {
		case call.Method == methodSend && strings.HasPrefix(call.Text(), "You said: "):
			answers[call.Text()] = index
		case call.Method == methodReact && fmt.Sprint(call.Params[keyReaction]) == reactionCleared:
			id, _ := call.Params[keyMessageID].(float64)
			cleared[id] = index
		case call.Method == methodSend && strings.HasPrefix(call.Text(), "<b>"):
			progresses++

			if progresses == 2 {
				progressAt = index
			}
		}
	}

	return answers, cleared, progressAt
}
