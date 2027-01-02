package reconcile

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	callID       = "call"
	stoppedName  = "Fix tests"
	loginTask    = "fix the login test"
	workWeb      = "work/web"
	storedID     = "stored"
	stoppedReply = `Stopped the session "Fix tests" of the project api.`
)

func TestAssistantReadsEveryRecentProjectAlsoBeyondTheFoldersSetting(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	records := filepath.Join(home, ".claude", "projects", "p")

	err := os.MkdirAll(records, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	folders := make([]string, 0, 2)

	for _, name := range []string{"a", "b"} {
		folder, absErr := filepath.Abs("tmp-project-recent-" + name)

		makeErr := errors.Join(absErr, os.MkdirAll(folder, 0o750))
		if makeErr != nil {
			t.Fatal(makeErr)
		}

		t.Cleanup(func() { _ = os.RemoveAll(folder) })

		writeErr := os.WriteFile(
			filepath.Join(records, name+".jsonl"), []byte(`{"cwd":"`+folder+`"}`+"\n"), 0o600,
		)
		if writeErr != nil {
			t.Fatal(writeErr)
		}

		folders = append(folders, folder)
	}

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 1, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolListProjects, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
	})

	answer := assistant.answers[0]

	for _, folder := range folders {
		entry := `{"project":"` + folder + `","projectName":"` + filepath.Base(folder) + `"}`
		if !strings.Contains(answer.text, entry) || answer.failed || answer.id != callID {
			t.Fatalf("answer = %+v, want %s", answer, entry)
		}
	}
}

func TestAssistantTellsProjectsOfTheSameNameApartByTheParentFolder(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	records := filepath.Join(home, ".claude", "projects", "p")

	err := os.MkdirAll(records, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	folders := make([]string, 0, 2)

	for _, parent := range []string{"work", "home"} {
		root, absErr := filepath.Abs("tmp-project-same-" + parent)
		folder := filepath.Join(root, "api")

		makeErr := errors.Join(absErr, os.MkdirAll(folder, 0o750))
		if makeErr != nil {
			t.Fatal(makeErr)
		}

		t.Cleanup(func() { _ = os.RemoveAll(root) })

		writeErr := os.WriteFile(
			filepath.Join(records, parent+".jsonl"), []byte(`{"cwd":"`+folder+`"}`+"\n"), 0o600,
		)
		if writeErr != nil {
			t.Fatal(writeErr)
		}

		folders = append(folders, folder)
	}

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: storedID, Folder: folders[0], ChatID: -100, ThreadID: 5, TopicName: stoppedName,
				Status: store.StatusPaused, StartedAt: time.Now(), EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false,
				WorkFolder:        "",
				OwnerNamed:        false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolListProjects, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
	})
	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolListSessions, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
	})

	projects := assistant.answers[0].text
	workEntry := `{"project":"` + folders[0] + `","projectName":"tmp-project-same-work/api"}`
	homeEntry := `{"project":"` + folders[1] + `","projectName":"tmp-project-same-home/api"}`
	session := `"projectName":"tmp-project-same-work/api","name":"Fix tests"`

	if !strings.Contains(projects, workEntry) || !strings.Contains(projects, homeEntry) ||
		!strings.Contains(assistant.answers[1].text, session) {
		t.Fatalf("answers = %+v, want each project with its parent folder", assistant.answers)
	}
}

func TestAssistantReadsTheSessionsAndCanPostTheirList(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: storedID, Folder: "/work/api", ChatID: -100, ThreadID: 5, TopicName: stoppedName,
				Status: store.StatusPaused, StartedAt: time.Now(), EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false,
				WorkFolder:        "",
				OwnerNamed:        false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolListSessions, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
	})
	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolShowSessions, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), stoppedName) && strings.Contains(call.text(), statePaused)
	})

	want := `[{"session":"stored","projectName":"api","name":"Fix tests","state":"Paused",` +
		`"atDesk":false}]`
	if assistant.answers[0].text != want || assistant.answers[0].failed ||
		assistant.answers[1].failed {
		t.Fatalf("answers = %+v, want %s", assistant.answers, want)
	}
}

func TestAssistantStartsASessionInARecentProjectAndGivesItTheTask(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	home := t.TempDir()
	records := filepath.Join(home, ".claude", "projects", "p")

	folder, err := filepath.Abs("tmp-project-start")

	err = errors.Join(
		err, os.MkdirAll(folder, 0o750), os.MkdirAll(records, 0o750),
		os.WriteFile(filepath.Join(records, "a.jsonl"), []byte(`{"cwd":"`+folder+`"}`+"\n"), 0o600),
	)

	t.Cleanup(func() { _ = os.RemoveAll(folder) })

	if err != nil {
		t.Fatal(err)
	}

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	session := &fakeSession{
		mutex: sync.Mutex{}, id: "new", pid: 4242, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
		Account: &fakeAccount{
			mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
			posts: nil, failOnPost: 0,
		},
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	current.startNew = func(context.Context, string, string) startedSession {
		return startedSession{session: session, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		session.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolStartSession, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		Arguments: map[string]string{argumentProject: folder, argumentTask: loginTask},
	})

	fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.name() == loginTask
	})
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+"Session started: https://t.me/c/701/501"+noticeClose
	})

	want := "Started a session in " + filepath.Base(folder) + ". The task went to it."
	if assistant.answers[0].text != want || assistant.answers[0].failed ||
		!slices.Equal(session.sent, []string{loginTask}) {
		t.Fatalf("answers = %+v, sent = %v, want %q", assistant.answers, session.sent, want)
	}
}

type unreachableSession struct {
	*fakeSession
}

func (unreachableSession) Send(string) error {
	return errNetwork
}

func TestAssistantSaysThatTheTaskDidNotReachTheNewSession(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	home := t.TempDir()
	records := filepath.Join(home, ".claude", "projects", "p")

	folder, err := filepath.Abs("tmp-project-unreached")

	err = errors.Join(
		err, os.MkdirAll(folder, 0o750), os.MkdirAll(records, 0o750),
		os.WriteFile(filepath.Join(records, "a.jsonl"), []byte(`{"cwd":"`+folder+`"}`+"\n"), 0o600),
	)

	t.Cleanup(func() { _ = os.RemoveAll(folder) })

	if err != nil {
		t.Fatal(err)
	}

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	session := unreachableSession{fakeSession: &fakeSession{
		mutex: sync.Mutex{}, id: "unreached", pid: 4242, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
		Account: &fakeAccount{
			mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
			posts: nil, failOnPost: 0,
		},
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	current.startNew = func(context.Context, string, string) startedSession {
		return startedSession{session: session, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		session.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: callID, Tool: toolStartSession, Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		Arguments: map[string]string{argumentProject: folder, argumentTask: loginTask},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Cannot reach the session: ")
	})

	want := toolAnswer{
		id: callID, failed: true,
		text: "Started a session in " + filepath.Base(folder) +
			". The task did not reach it. Its topic has the reason.",
	}
	if assistant.answers[0] != want {
		t.Fatalf("answer = %+v, want %+v", assistant.answers[0], want)
	}
}

func TestAssistantStartsASessionByTheNameOfARecentProject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		folders []string
		project string
		started string
		want    toolAnswer
	}{
		{
			name: "a name with the parent folder", folders: []string{"home/web", workWeb},
			project: workWeb, started: workWeb,
			want: toolAnswer{id: callID, text: "Started a session in work/web.", failed: false},
		},
		{
			name: "a simple name", folders: []string{"work/api", workWeb},
			project: "web", started: workWeb,
			want: toolAnswer{id: callID, text: "Started a session in web.", failed: false},
		},
		{
			name: "a name of more than one project", folders: []string{"a/work/web", "b/work/web"},
			project: workWeb, started: "",
			want: toolAnswer{
				id: callID, failed: true,
				text: "The name work/web is not unique. Use the path that list_projects gives. " +
					"Nothing was started.",
			},
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			home := t.TempDir()
			records := filepath.Join(home, ".claude", "projects", "p")
			root, err := filepath.Abs("tmp-project-named-" + strconv.Itoa(index))

			t.Cleanup(func() { _ = os.RemoveAll(root) })

			err = errors.Join(err, os.MkdirAll(records, 0o750))

			for number, relative := range test.folders {
				folder := filepath.Join(root, relative)
				err = errors.Join(
					err, os.MkdirAll(folder, 0o750),
					os.WriteFile(
						filepath.Join(records, strconv.Itoa(number)+".jsonl"),
						[]byte(`{"cwd":"`+folder+`"}`+"\n"), 0o600,
					),
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			assistant := &fakeAssistant{
				mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
				sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
			}
			session := &fakeSession{
				mutex: sync.Mutex{}, id: "named", pid: 4242, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
				Account: &fakeAccount{
					mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
					posts: nil, failOnPost: 0,
				},
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.assistant.session = assistant
			started := ""
			current.startNew = func(_ context.Context, folder, _ string) startedSession {
				started = folder

				return startedSession{session: session, err: nil}
			}
			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				session.Stop()
				current.forwarders.Wait()
				stop()
				running.Wait()
			})

			current.handleAssistantEvent(t.Context(), assistant, owned.Event{
				Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: callID, Tool: toolStartSession, Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
				Arguments: map[string]string{argumentProject: test.project},
			})

			wantFolder := ""
			if test.started != "" {
				wantFolder = filepath.Join(root, test.started)
			}

			if assistant.answers[0] != test.want || started != wantFolder {
				t.Fatalf("answer = %+v, folder = %q, want %+v in %q",
					assistant.answers[0], started, test.want, wantFolder)
			}
		})
	}
}

func TestAssistantStartsNothingWhenTheProjectCannotStart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		recorded   string
		gone       bool
		startFails bool
		topics     int
		want       string
	}{
		{
			name: "not a recent project", recorded: "-other", gone: false, startFails: false, topics: 0,
			want: "This project is not in the recent list. Send /new again. Nothing was started.",
		},
		{
			name: "a folder that is gone", recorded: "", gone: true, startFails: false, topics: 0,
			want: "no longer exists. Nothing was started.",
		},
		{
			name: "a session that does not start", recorded: "", gone: false, startFails: true, topics: 1,
			want: "The session did not start. The chat has the reason.",
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			home := t.TempDir()
			records := filepath.Join(home, ".claude", "projects", "p")
			folder, err := filepath.Abs("tmp-project-refused-" + strconv.Itoa(index))
			record := []byte(`{"cwd":"` + folder + test.recorded + `"}` + "\n")

			err = errors.Join(
				err, os.MkdirAll(folder, 0o750), os.MkdirAll(records, 0o750),
				os.WriteFile(filepath.Join(records, "a.jsonl"), record, 0o600),
			)

			t.Cleanup(func() { _ = os.RemoveAll(folder) })

			if test.gone {
				err = errors.Join(err, os.RemoveAll(folder))
			}

			if err != nil {
				t.Fatal(err)
			}

			assistant := &fakeAssistant{
				mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
				sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
				Account: &fakeAccount{
					mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
					posts: nil, failOnPost: 0,
				},
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.assistant.session = assistant
			current.startNew = func(context.Context, string, string) startedSession {
				if !test.startFails {
					t.Error("a session started")
				}

				return startedSession{session: nil, err: errNetwork}
			}
			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleAssistantEvent(t.Context(), assistant, owned.Event{
				Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: callID, Tool: toolStartSession, Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
				Arguments: map[string]string{argumentProject: folder},
			})

			if !assistant.answers[0].failed ||
				!strings.Contains(assistant.answers[0].text, test.want) ||
				len(fake.all(methodCreateTopic)) != test.topics ||
				len(current.state.Sessions) != 0 {
				t.Fatalf("answers = %+v, sessions = %v, want a failure and no session",
					assistant.answers, current.state.Sessions)
			}
		})
	}
}

func TestAssistantStopsASessionAsCloseDoesUnlessItIsAtTheDeskOrOpeningOrEnded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		status  store.SessionStatus
		desk    bool
		running bool
		opening bool
		want    toolAnswer
		closed  int
	}{
		{
			name: "an unknown session", id: "other", status: store.StatusOpen, desk: false,
			running: false, opening: false, closed: 0,
			want: toolAnswer{id: callID, text: "No session has this id.", failed: true},
		},
		{
			name: "a session at the desk", id: storedID, status: store.StatusOpen, desk: true,
			running: false, opening: false, closed: 0,
			want: toolAnswer{
				id: callID, failed: true,
				text: `Not stopped: the session "Fix tests" of the project api is at the desk ` +
					"and can be closed only at the desk.",
			},
		},
		{
			name: "an ended session", id: storedID, status: store.StatusEnded, desk: true,
			running: false, opening: false, closed: 0,
			want: toolAnswer{
				id: callID, failed: false,
				text: `Already ended: the session "Fix tests" of the project api.`,
			},
		},
		{
			name: "a running session", id: storedID, status: store.StatusOpen, desk: false,
			running: true, opening: false, closed: 1,
			want: toolAnswer{id: callID, text: stoppedReply, failed: false},
		},
		{
			name: "a paused session", id: storedID, status: store.StatusPaused, desk: false,
			running: false, opening: false, closed: 1,
			want: toolAnswer{id: callID, text: stoppedReply, failed: false},
		},
		{
			name: "a session that opens at the desk", id: storedID, status: store.StatusPaused,
			desk: false, running: false, opening: true, closed: 0,
			want: toolAnswer{
				id: callID, failed: true,
				text: `Not stopped: the session "Fix tests" of the project api is opening at the desk.`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			assistant := &fakeAssistant{
				mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
				sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
			}
			session := &fakeSession{
				mutex: sync.Mutex{}, id: storedID, pid: 4242, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: storedID, Folder: "/work/api", ChatID: -100, ThreadID: 5, TopicName: stoppedName,
						Status: test.status, StartedAt: time.Now(), EndedAt: time.Time{}, ProcessID: 0,
						ProgressMessageID: 0, Prompted: true, Desk: test.desk,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.assistant.session = assistant

			if test.running {
				current.adopt(topicKey{chatID: -100, threadID: 5}, session, true)
			}

			if test.opening {
				topic := topicKey{chatID: -100, threadID: 5}
				current.openings.topics[topic] = &deskOpening{
					topic: topic, folder: "", conversationID: storedID, buttonMessage: 0,
					cancel: nil, until: time.Now().Add(time.Hour),
				}
			}

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				session.Stop()
				current.forwarders.Wait()
				stop()
				running.Wait()
			})

			current.handleAssistantEvent(t.Context(), assistant, owned.Event{
				Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: callID, Tool: toolStopSession, Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
				Arguments: map[string]string{argumentSession: test.id},
			})

			if test.closed > 0 {
				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.buttons()[openAtDeskButton] == openAtDeskPrefix+"5"
				})
				fake.waitFor(t, methodClose, func(call telegramCall) bool { return call.thread() == 5 })
			}

			found := current.record(storedID)
			ended := found.Status == store.StatusEnded

			if assistant.answers[0] != test.want || len(current.live) != 0 ||
				ended != (test.closed > 0 || test.status == store.StatusEnded) ||
				(test.running && session.stops == 0) {
				t.Fatalf("answers = %+v, status = %v, want %+v", assistant.answers, found.Status, test.want)
			}
		})
	}
}

func TestAssistantGetsAFailureForAnUnknownToolOrAMissingArgument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tool string
		want string
	}{
		{tool: "delete_files", want: "There is no tool delete_files."},
		{tool: toolStartSession, want: "The argument project is missing."},
		{tool: toolStopSession, want: "The argument session is missing."},
	}

	for _, test := range tests {
		t.Run(test.tool, func(t *testing.T) {
			t.Parallel()

			assistant := &fakeAssistant{
				mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
				sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.assistant.session = assistant

			current.handleAssistantEvent(t.Context(), assistant, owned.Event{
				Kind: owned.EventToolCall, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: callID, Tool: test.tool, Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: map[string]string{},
			})

			want := toolAnswer{id: callID, text: test.want, failed: true}
			if assistant.answers[0] != want {
				t.Fatalf("answer = %+v, want %+v", assistant.answers[0], want)
			}
		})
	}
}
