package attached

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	skillName   = "deploy"
	skillLine   = skillName + " prod"
	mcpName     = "plugin:acme:ask (MCP)"
	compactName = "compact"
	effortName  = "effort"
	clearName   = "clear"
	afterText   = "after"
	freshLane   = "new"
	oldLane     = "old"
	askName     = "acme:ask"
)

func TestOnlyACommandThatIsSafeAtTheDeskReachesTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		line        string
		wantCommand string
		wantArgs    string
		wantRefusal string
	}{
		{
			name: "a skill", line: skillLine,
			wantCommand: skillName, wantArgs: "prod",
			wantRefusal: "",
		},
		{
			name: "an MCP name with arguments", line: mcpName + " why now",
			wantCommand: mcpName, wantArgs: "why now",
			wantRefusal: "",
		},
		{
			name: "the longest of two listed names", line: askName + " (MCP) why",
			wantCommand: askName + " (MCP)", wantArgs: "why",
			wantRefusal: "",
		},
		{
			name: "a tested command", line: compactName,
			wantCommand: compactName, wantArgs: "",
			wantRefusal: "",
		},
		{
			name: "effort with an argument", line: effortName + " high",
			wantCommand: effortName, wantArgs: "high",
			wantRefusal: "",
		},
		{
			name: "effort with no argument", line: effortName,
			wantCommand: "", wantArgs: "",
			wantRefusal: "/effort works only at the desk, because it can open a window there.",
		},
		{
			name: "a window", line: "config",
			wantCommand: "", wantArgs: "",
			wantRefusal: "/config works only at the desk, because it can open a window there.",
		},
		{
			name: "an alias", line: "cost",
			wantCommand: "", wantArgs: "",
			wantRefusal: "This session has no command /cost.",
		},
		{
			name: "a longer name", line: "deployment",
			wantCommand: "", wantArgs: "",
			wantRefusal: "This session has no command /deployment.",
		},
		{
			name: "an unknown name before a line break", line: "deploi\nmore text",
			wantCommand: "", wantArgs: "",
			wantRefusal: "This session has no command /deploi.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			queues := newPromptQueues(promptTiming{
				pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
			}, func(context.Context, string) bool { return false })
			_, _ = queues.next(t.Context(), t.Context(), "a")
			queues.keepCommandsUntilRefresh(t.Context(), t.Context(), "a", []owned.Command{
				{Name: skillName, Description: "", Origin: owned.OriginOwner},
				{Name: mcpName, Description: "", Origin: owned.OriginPlugin},
				{Name: askName, Description: "", Origin: owned.OriginPlugin},
				{Name: askName + " (MCP)", Description: "", Origin: owned.OriginPlugin},
				{Name: compactName, Description: "", Origin: owned.OriginAgent},
				{Name: effortName, Description: "", Origin: owned.OriginAgent},
				{Name: "config", Description: "", Origin: owned.OriginAgent},
			})

			_, err := queues.offerCommand("a", test.line, func() {}, func(CommandResult) {})
			prompt, found := queues.next(t.Context(), t.Context(), "a")

			if test.wantRefusal != "" {
				if err == nil || err.Error() != test.wantRefusal || found {
					t.Fatalf("error = %v, handed = %v, want %q", err, found, test.wantRefusal)
				}

				return
			}

			if err != nil || !found || prompt.command != test.wantCommand || prompt.args != test.wantArgs {
				t.Fatalf("error = %v, handed = %+v", err, prompt)
			}
		})
	}
}

func TestTheListForTheOwnerLeavesOutWindowsAndGivesMCPCommandsToThePlugins(t *testing.T) {
	t.Parallel()

	stopped, stop := context.WithCancel(context.Background())
	stop()

	driver := New(t.TempDir())
	driver.prompts = newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	driver.holdLane(laneTarget{key: "a", sessionID: "a", processID: 0})
	_, _ = driver.prompts.next(t.Context(), t.Context(), "a")
	request := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/commands", strings.NewReader(
			`{"session":"a","commands":[{"name":"config","source":"builtin"},`+
				`{"name":"acme:ask","source":"mcp"}]}`,
		),
	)

	driver.requestHandler(stopped, noFiles, func(Event) {}).ServeHTTP(httptest.NewRecorder(), request)

	got, err := driver.Commands(t.Context(), "a")

	want := []owned.Command{{Name: askName, Description: "", Origin: owned.OriginPlugin}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Commands() = %+v, %v, want %+v", got, err, want)
	}
}

func TestPromptsAndCommandsOfOneSessionLeaveInOrderAndNeverToAnother(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	skill := []owned.Command{{Name: skillName, Description: "", Origin: owned.OriginOwner}}

	_, _ = queues.next(t.Context(), t.Context(), "a")
	_, _ = queues.next(t.Context(), t.Context(), "b")
	queues.keepCommandsUntilRefresh(t.Context(), t.Context(), "a", skill)

	first := queues.offer("a", "first", func(PromptResult) {})
	_, skillErr := queues.offerCommand("a", skillName, func() {}, func(CommandResult) {})
	errs := []error{
		first,
		skillErr,
		queues.offer("a", "last", func(PromptResult) {}),
	}
	_, refused := queues.offerCommand("b", skillName, func() {}, func(CommandResult) {})

	var got []string

	for range 3 {
		prompt, found := queues.next(t.Context(), t.Context(), "a")
		if found {
			got = append(got, prompt.text+prompt.command)
		}
	}

	_, foundB := queues.next(t.Context(), t.Context(), "b")

	if errors.Join(errs...) != nil || !errors.Is(refused, errNoCommands) || foundB ||
		!slices.Equal(got, []string{"first", skillName, "last"}) {
		t.Fatalf("errors = %v %v, got = %v, b = %v", errs, refused, got, foundB)
	}
}

func TestASessionAfterAClearKeepsItsListAndItsWaitingMessages(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan CommandResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), oldLane)
	queues.keepCommandsUntilRefresh(t.Context(), t.Context(), oldLane,
		[]owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}})

	fresh, offered := queues.offerCommand(
		oldLane, clearName, func() {}, func(result CommandResult) { results <- result },
	)
	clearing, _ := queues.next(t.Context(), t.Context(), oldLane)
	waiting := queues.offer(oldLane, afterText, func(PromptResult) {})

	queues.finish(oldLane, clearing.id, CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: freshLane, Key: "", Fresh: false, unknown: false,
	})

	list, listErr := queues.takeCommandsAndRefresh(freshLane)
	after, found := queues.next(t.Context(), t.Context(), freshLane)

	if !fresh || offered != nil || waiting != nil || listErr != nil || len(list) != 1 || !found ||
		after.text != afterText || (<-results) != (CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: freshLane, Key: "", Fresh: true, unknown: false,
	}) {
		t.Fatalf("errors = %v %v %v, list = %v, after = %v", offered, waiting, listErr, list, found)
	}
}

func TestTheListOfASessionWithManyCommandsIsAccepted(t *testing.T) {
	t.Parallel()

	stopped, stop := context.WithCancel(context.Background())
	stop()

	body := `{"session":"a","commands":[{"name":"deploy","source":"plugin","description":"` +
		strings.Repeat("x", 1<<17) + `"}]}`
	request := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/commands", strings.NewReader(body),
	)
	response := httptest.NewRecorder()

	New(t.TempDir()).requestHandler(stopped, noFiles, func(Event) {}).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want the list accepted", response.Code)
	}
}

func TestAResultGivesItsTextElseTheEntriesForTheOwner(t *testing.T) {
	t.Parallel()

	withText := resultRequest{
		Session: "a", ID: "1", Entered: true, Text: "done", Context: []string{"other"},
		Unknown: false, SessionNow: "a",
	}.result()
	withContext := resultRequest{
		Session: "a", ID: "1", Entered: true, Text: "",
		Context: []string{"<system-reminder>hidden</system-reminder>", "## Context", "more"},
		Unknown: false, SessionNow: "a",
	}.result()

	if withText.Text != "done" || withContext.Text != "## Context\nmore" {
		t.Fatalf("texts = %q and %q", withText.Text, withContext.Text)
	}
}

func TestACommandThatClaudeCodeDoesNotKnowGivesTheRefusalOfAnUnknownName(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan CommandResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), "a")
	queues.keepCommandsUntilRefresh(t.Context(), t.Context(), "a",
		[]owned.Command{{Name: skillName, Description: "", Origin: owned.OriginOwner}})
	_, err := queues.offerCommand(
		"a", skillLine, func() {}, func(result CommandResult) { results <- result },
	)
	prompt, _ := queues.next(t.Context(), t.Context(), "a")

	queues.finish("a", prompt.id, resultRequest{
		Session: "a", ID: prompt.id, Entered: false, Text: "", Context: nil, Unknown: true,
		SessionNow: "a",
	}.result())

	if got := <-results; err != nil || got.Refusal != "This session has no command /deploy." {
		t.Fatalf("error = %v, refusal = %q", err, got.Refusal)
	}
}

func TestTheOldKeyOfAClearedSessionLastsOnlyAsLongAsTheSession(t *testing.T) {
	t.Parallel()

	driver := New(t.TempDir())

	driver.holdLane(laneTarget{key: oldLane, sessionID: oldLane, processID: 0})
	driver.keepLanes(nil)
	_, whileWaiting := driver.laneID(t.Context(), oldLane)
	driver.settleLane(oldLane, CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: freshLane, Key: "", Fresh: true, unknown: false,
	})
	moved, afterResult := driver.laneID(t.Context(), oldLane)
	driver.keepLanes(nil)
	_, afterEnd := driver.laneID(t.Context(), oldLane)

	if !whileWaiting || !afterResult || moved != freshLane || afterEnd {
		t.Fatalf("lane = %v %v %q %v", whileWaiting, afterResult, moved, afterEnd)
	}
}

func TestAFailedSecondClearStillGivesTheKeyOfTheFirst(t *testing.T) {
	t.Parallel()

	driver := New(t.TempDir())

	driver.holdLane(laneTarget{key: oldLane, sessionID: oldLane, processID: 0})
	driver.holdLane(laneTarget{key: oldLane, sessionID: oldLane, processID: 0})
	driver.settleLane(oldLane, CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: freshLane, Key: "", Fresh: true, unknown: false,
	})

	key := driver.settleLane(oldLane, CommandResult{
		Entered: false, Refusal: "", Text: "", SessionID: "", Key: "", Fresh: false, unknown: false,
	})
	if key != freshLane {
		t.Fatalf("key = %q, want %q", key, freshLane)
	}
}

const hostKey = "host-1"

func TestTheKeyAfterAClearFollowsTheNewIDOnlyOutsideTheDesktopApp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		host   string
		key    string
		wanted string
	}{
		{name: "a terminal", host: "", key: oldLane, wanted: freshLane},
		{name: "the desktop app", host: hostKey, key: hostKey, wanted: hostKey},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			pid := strconv.Itoa(os.Getpid())
			folder := filepath.Join(home, ".claude", "sessions")

			err := os.MkdirAll(folder, 0o750)
			if err == nil {
				err = os.WriteFile(filepath.Join(folder, pid+".json"), []byte(
					`{"pid":`+pid+`,"sessionId":"old","hostSessionId":"`+test.host+`"}`,
				), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			driver := New(home)
			driver.prompts = newPromptQueues(promptTiming{
				pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
			}, func(context.Context, string) bool { return false })
			results := make(chan CommandResult, 1)

			_, _ = driver.prompts.next(t.Context(), t.Context(), oldLane)
			driver.prompts.keepCommandsUntilRefresh(t.Context(), t.Context(), oldLane,
				[]owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}})

			fresh, err := driver.RunCommand(
				t.Context(), test.key, clearName, func(result CommandResult) { results <- result },
			)
			if err != nil || !fresh {
				t.Fatalf("RunCommand() = %v, %v", fresh, err)
			}

			prompt, _ := driver.prompts.next(t.Context(), t.Context(), oldLane)

			driver.prompts.finish(oldLane, prompt.id, resultRequest{
				Session: oldLane, ID: prompt.id, Entered: true, Text: "", Context: nil, Unknown: false,
				SessionNow: freshLane,
			}.result())

			if got := <-results; got.Key != test.wanted || got.SessionID != freshLane {
				t.Fatalf("key = %q, session = %q, want %q", got.Key, got.SessionID, test.wanted)
			}
		})
	}
}

func TestAClearOfATerminalSessionEndsWithAKindOfItsOwn(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(termRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(
		`{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"/work/app","reason":"clear"}`,
	))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	driver.lookup = func(context.Context, int) (owned.Process, bool) {
		return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: termCommand}, true
	}

	got, ok := driver.Handle(t.Context(), wrapped)

	if !ok || got.Kind != EventClearEnd || got.Text != "" {
		t.Fatalf("Handle() = %+v, %v", got, ok)
	}
}

func TestAMessageAfterAClearWaitsForTheResultAndGoesToTheNewID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		host     string
		clearKey string
		nextKey  string
	}{
		{name: "a terminal", host: "", clearKey: oldLane, nextKey: oldLane},
		{
			name: "a terminal that already has the new key",
			host: "", clearKey: oldLane, nextKey: freshLane,
		},
		{name: "the desktop app", host: hostKey, clearKey: hostKey, nextKey: hostKey},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			pid := strconv.Itoa(os.Getpid())
			folder := filepath.Join(home, ".claude", "sessions")
			path := filepath.Join(folder, pid+".json")

			err := os.MkdirAll(folder, 0o750)
			if err == nil {
				err = os.WriteFile(path, []byte(
					`{"pid":`+pid+`,"sessionId":"old","hostSessionId":"`+test.host+`"}`,
				), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			driver := New(home)
			driver.prompts = newPromptQueues(promptTiming{
				pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
			}, func(context.Context, string) bool { return false })

			_, _ = driver.prompts.next(t.Context(), t.Context(), oldLane)
			driver.prompts.keepCommandsUntilRefresh(t.Context(), t.Context(), oldLane,
				[]owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}})
			_, runErr := driver.RunCommand(t.Context(), test.clearKey, clearName, func(CommandResult) {})
			clearing, _ := driver.prompts.next(t.Context(), t.Context(), oldLane)
			writeErr := os.WriteFile(path, []byte(
				`{"pid":`+pid+`,"sessionId":"`+freshLane+`","hostSessionId":"`+test.host+`"}`,
			), 0o600)

			offerErr := driver.Offer(t.Context(), test.nextKey, afterText, func(PromptResult) {})
			driver.prompts.finish(oldLane, clearing.id, resultRequest{
				Session: oldLane, ID: clearing.id, Entered: true, Text: "", Context: nil, Unknown: false,
				SessionNow: freshLane,
			}.result())
			after, found := driver.prompts.next(t.Context(), t.Context(), freshLane)

			if runErr != nil || writeErr != nil || offerErr != nil || !found || after.text != afterText {
				t.Fatalf("errors = %v %v %v, found = %v", runErr, writeErr, offerErr, found)
			}
		})
	}
}

func TestASecondClearFromTheNewKeyGivesTheNewestKey(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	pid := strconv.Itoa(os.Getpid())
	folder := filepath.Join(home, ".claude", "sessions")
	path := filepath.Join(folder, pid+".json")

	err := os.MkdirAll(folder, 0o750)
	if err == nil {
		err = os.WriteFile(path, []byte(`{"pid":`+pid+`,"sessionId":"old"}`), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)
	driver.prompts = newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	keys := make(chan string, 2)

	_, _ = driver.prompts.next(t.Context(), t.Context(), oldLane)
	driver.prompts.keepCommandsUntilRefresh(t.Context(), t.Context(), oldLane,
		[]owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}})
	_, firstErr := driver.RunCommand(
		t.Context(), oldLane, clearName, func(result CommandResult) { keys <- result.Key },
	)
	first, _ := driver.prompts.next(t.Context(), t.Context(), oldLane)
	writeErr := os.WriteFile(path, []byte(`{"pid":`+pid+`,"sessionId":"`+freshLane+`"}`), 0o600)
	_, secondErr := driver.RunCommand(
		t.Context(), freshLane, clearName, func(result CommandResult) { keys <- result.Key },
	)

	driver.prompts.finish(oldLane, first.id, resultRequest{
		Session: oldLane, ID: first.id, Entered: true, Text: "", Context: nil, Unknown: false,
		SessionNow: freshLane,
	}.result())
	second, found := driver.prompts.next(t.Context(), t.Context(), freshLane)
	driver.prompts.finish(freshLane, second.id, resultRequest{
		Session: freshLane, ID: second.id, Entered: true, Text: "", Context: nil, Unknown: false,
		SessionNow: "newest",
	}.result())

	if firstErr != nil || writeErr != nil || secondErr != nil || !found ||
		<-keys != freshLane || <-keys != "newest" {
		t.Fatalf("errors = %v %v %v, found = %v", firstErr, writeErr, secondErr, found)
	}
}

func TestAMessageAfterTheAppMovedAClearedSessionToANewProcessGoesToTheNewID(t *testing.T) {
	t.Parallel()

	stopped, stop := context.WithCancel(context.Background())
	stop()

	home := t.TempDir()
	pid := strconv.Itoa(os.Getpid())
	nextPID := strconv.Itoa(os.Getppid())
	folder := filepath.Join(home, ".claude", "sessions")

	err := os.MkdirAll(folder, 0o750)
	if err == nil {
		err = os.WriteFile(filepath.Join(folder, pid+".json"), []byte(
			`{"pid":`+pid+`,"sessionId":"old","hostSessionId":"`+hostKey+`"}`,
		), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)
	driver.prompts = newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })

	_, _ = driver.prompts.next(t.Context(), t.Context(), oldLane)
	driver.prompts.keepCommandsUntilRefresh(t.Context(), t.Context(), oldLane,
		[]owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}})
	_, runErr := driver.RunCommand(t.Context(), hostKey, clearName, func(CommandResult) {})
	_, taken := driver.prompts.next(t.Context(), t.Context(), oldLane)
	removeErr := os.Remove(filepath.Join(folder, pid+".json"))
	writeErr := os.WriteFile(filepath.Join(folder, nextPID+".json"), []byte(
		`{"pid":`+nextPID+`,"sessionId":"`+freshLane+`","hostSessionId":"`+hostKey+`"}`,
	), 0o600)
	_, _ = driver.prompts.next(stopped, t.Context(), freshLane)

	offerErr := driver.Offer(t.Context(), hostKey, afterText, func(PromptResult) {})
	after, found := driver.prompts.next(t.Context(), t.Context(), freshLane)

	if runErr != nil || !taken || removeErr != nil || writeErr != nil || offerErr != nil || !found ||
		after.text != afterText {
		t.Fatalf("errors = %v %v %v %v, found = %v", runErr, removeErr, writeErr, offerErr, found)
	}
}

func TestTheResultOfACommandWithALongTextIsAccepted(t *testing.T) {
	t.Parallel()

	body := `{"session":"a","id":"1","entered":true,"text":"` + strings.Repeat("x", 1<<17) + `"}`
	request := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/result", strings.NewReader(body),
	)
	response := httptest.NewRecorder()

	New(t.TempDir()).requestHandler(t.Context(), noFiles, func(Event) {}).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want the result accepted", response.Code)
	}
}

func TestTheWaitingRequestOfTheAddOnEndsWhenTheListIsAskedFor(t *testing.T) {
	t.Parallel()

	stopped, stop := context.WithCancel(context.Background())
	stop()

	queues := newPromptQueues(promptTiming{
		pollWait: longWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	ended := make(chan struct{})

	_, _ = queues.next(stopped, t.Context(), "a")

	go func() {
		defer close(ended)

		queues.keepCommandsUntilRefresh(t.Context(), t.Context(), "a", nil)
	}()

	_, askErr := queues.takeCommandsAndRefresh("a")
	for askErr != nil {
		runtime.Gosched()

		_, askErr = queues.takeCommandsAndRefresh("a")
	}

	select {
	case <-ended:
	case <-time.After(longWait / 2):
		t.Fatal("the request of the add-on did not end")
	}
}
