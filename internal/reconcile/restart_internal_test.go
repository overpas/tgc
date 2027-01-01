package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
	methodReopen   = "reopenForumTopic"
	methodClose    = "closeForumTopic"
	methodDelete   = "deleteForumTopic"
	methodEdit     = "editMessageText"
	endedProject   = "/work/ended"
	endedTopicName = "Fix build"
	sentinelText   = "sentinel"
	goOnText       = "go on"
)

var errCannotContinue = errors.New("claude cannot continue it")

func TestCommandsAndEmptyMessagesInAnEndedTopicAreAnswered(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name       string
		text       string
		desk       bool
		inProgress bool
		answers    []string
	}{
		{"no text", "", false, false, []string{noticeOpen + onlyTextAndFilesText + noticeClose}},
		{
			"stop", "/" + commandStop, false, false,
			[]string{noticeOpen + endedCommandText + noticeClose},
		},
		{
			"mode", "/" + commandMode, false, false,
			[]string{noticeOpen + endedCommandText + noticeClose},
		},
		{
			"model", "/" + commandModel, false, false,
			[]string{noticeOpen + endedCommandText + noticeClose},
		},
		{
			"effort", "/" + commandEffort, false, false,
			[]string{noticeOpen + endedCommandText + noticeClose},
		},
		{
			"close", "/" + commandClose, false, false,
			[]string{noticeOpen + endedCommandText + noticeClose},
		},
		{
			"desk session with no conversation id", goOnText, true, false,
			[]string{noticeOpen + noConversationText + noticeClose},
		},
		{"topic deletion in progress", goOnText, false, true, nil},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "ended-answered-" + strconv.Itoa(index)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended,
						EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: test.desk, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
				SpeechEngine: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.deletions.inProgress[sessionID] = test.inProgress

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})
			current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+sentinelText+noticeClose
			})

			var answers []string

			for _, call := range fake.all(methodSendMessage) {
				if call.text() != noticeOpen+sentinelText+noticeClose {
					answers = append(answers, call.text())
				}
			}

			found := current.record(sessionID)
			got := []any{
				answers, len(fake.all(methodReopen)), len(current.live), found.Status,
				found.EndedAt.Equal(ended),
			}

			if want := []any{test.answers, 0, 0, store.StatusEnded, true}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: one answer and a session that stays ended", got, want)
			}
		})
	}
}

func TestStartThatItsSurroundingsRefuseLeavesTheEndedSessionEnded(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name      string
		subfolder string
		live      bool
		prefix    string
		suffix    string
		refuses   bool
		starts    int
	}{
		{
			"folder gone", "gone", false, "Cannot continue this session. The folder ",
			" no longer exists. The session stays ended.", false, 0,
		},
		{"open at the desk", "", true, deskText, "", false, 0},
		{
			"claude cannot continue", "", false, "Cannot continue this session: ",
			" The session stays ended.", true, 1,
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
			sessionID := "ended-refused-" + strconv.Itoa(index)
			liveID := "unrelated"

			if test.live {
				liveID = sessionID
			}

			pid := strconv.Itoa(os.Getpid())

			record, err := json.Marshal(map[string]any{
				"sessionId": liveID, "pid": os.Getpid(), "cwd": home, "kind": "interactive",
			})
			if err == nil {
				err = os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o750)
			}

			if err == nil {
				err = os.WriteFile(
					filepath.Join(home, ".claude", "sessions", pid+".json"), record, 0o600,
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: nil, err: nil}
			if test.refuses {
				continuer.err = errCannotContinue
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
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: filepath.Join(t.TempDir(), test.subfolder),
						ChatID: deskChat, ThreadID: deskThread, TopicName: endedTopicName,
						Status: store.StatusEnded, StartedAt: ended, EndedAt: ended, ProcessID: 0,
						ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "",
						StartID: "", FreshConversation: false,
						WorkFolder: "",
						OwnerNamed: false,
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
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
				SpeechEngine: nil,
			})

			current.startContinued = continuer.start

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			answer := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), noticeOpen+test.prefix) &&
					strings.HasSuffix(call.text(), test.suffix+noticeClose)
			})

			found := current.record(sessionID)
			got := []any{
				len(fake.all(methodSendMessage)), len(fake.all(methodReopen)), len(current.live),
				found.Status, found.EndedAt.Equal(ended), len(continuer.started()),
			}

			if want := []any{1, 0, 0, store.StatusEnded, true, test.starts}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v after the answer %q", got, want, answer.text())
			}
		})
	}
}

func TestMessageInTheTopicOfAnEndedSessionOfTgcStartsItAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -30)
	folder := t.TempDir()

	const (
		sessionID = "ended-again-tgc"
		text      = "write the report again"
		pid       = 4321
	)

	started := &fakeSession{
		mutex: sync.Mutex{}, id: sessionID, pid: pid, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: started, err: nil}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: sessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "",
				StartID: "", FreshConversation: false,
				WorkFolder: "", OwnerNamed: false,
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
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.startContinued = continuer.start

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(started.Stop)

	dueBefore := dueForDeletion(*current.record(sessionID), time.Now(), current.settings.inUse)
	topic := topicKey{chatID: deskChat, threadID: deskThread}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: text,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	current.deleteDue()
	current.sendNotice(topic, sentinelText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+sentinelText+noticeClose
	})

	found := current.record(sessionID)

	got := []any{
		dueBefore, continuer.started(), started.texts(), len(fake.all(methodReopen)),
		len(fake.all(methodDelete)), len(fake.all(methodClose)), found.Status, found.EndedAt.IsZero(),
		found.Desk, found.ProcessID, found.ID, current.live[topic] != nil,
	}

	want := []any{
		true,
		[]continueCall{{folder: folder, sessionID: sessionID, prompted: true}},
		[]string{text},
		1, 0, 0, store.StatusOpen, true, false, pid, sessionID, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a resumed session of tgc that no timer deletes", got, want)
	}
}

func TestMessageInTheTopicOfAnEndedDeskSessionStartsItUnderTgc(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -1)
	folder := t.TempDir()

	const (
		conversationID = "ended-again-conversation"
		text           = "continue from the phone"
		pid            = 4322
		answer         = "You said: continue from the phone"
	)

	started := &fakeSession{
		mutex: sync.Mutex{}, id: conversationID, pid: pid, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: started, err: nil}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
				ConversationID: conversationID, StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.startContinued = continuer.start

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(started.Stop)

	current.desks.retryAt[deskKey] = time.Now().Add(time.Hour)

	topic := topicKey{chatID: deskChat, threadID: deskThread}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: text,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	current.handleSessionEvent(t.Context(), sessionEvent{
		live: current.live[topic], event: owned.Event{
			Arguments: nil,
			Kind:      owned.EventResult, Text: answer, Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == answer
	})

	var texts []string

	fake.mutex.Lock()

	for _, call := range fake.calls {
		if call.method == methodSendMessage || call.method == methodReopen {
			texts = append(texts, call.method+":"+call.text())
		}
	}

	fake.mutex.Unlock()

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	listing := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), endedTopicName)
	})

	found := current.record(conversationID)

	_, hasDesk := current.desks.sessions[deskKey]
	_, waits := current.desks.retryAt[deskKey]

	got := []any{
		continuer.started(), started.texts(), current.record(deskKey) == nil, found.Desk,
		found.ConversationID, found.Status, found.EndedAt.IsZero(), found.ProcessID, found.Prompted,
		hasDesk, waits, strings.Contains(listing.text(), separator+deskMark+separator),
	}

	want := []any{
		[]continueCall{{folder: folder, sessionID: conversationID, prompted: true}},
		[]string{text},
		true, false, "", store.StatusOpen, true, pid, true, false, false, false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a session of tgc with the conversation id as its id", got, want)
	}

	wantCalls := []string{
		methodReopen + ":",
		methodSendMessage + ":" + noticeOpen + runsInTgcText + noticeClose,
	}
	answerAt := slices.Index(texts, methodSendMessage+":"+answer)

	if len(texts) < len(wantCalls) || !reflect.DeepEqual(texts[:len(wantCalls)], wantCalls) ||
		answerAt != len(wantCalls) {
		t.Fatalf("calls = %q, want the reopen, the note, then the answer", texts)
	}
}

func TestEndedDeskSessionStartsInTheFolderWhereItRan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		exists  bool
		started bool
	}{
		{"folder of the desk session exists", true, true},
		{"folder of the desk session is gone", false, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			ended := time.Now().AddDate(0, 0, -1)
			project := t.TempDir()
			workFolder := filepath.Join(project, ".claude", "worktrees", "x")

			if test.exists {
				mkdirErr := os.MkdirAll(workFolder, 0o750)
				if mkdirErr != nil {
					t.Fatal(mkdirErr)
				}
			}

			const conversationID = "ended-in-worktree"

			started := &fakeSession{
				mutex: sync.Mutex{}, id: conversationID, pid: 4323, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: started, err: nil}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: deskKey, Folder: project, ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended,
						EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
						ConversationID: conversationID, StartID: "", FreshConversation: false,
						WorkFolder: workFolder, OwnerNamed: false,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
				SpeechEngine: nil,
			})

			current.startContinued = continuer.start

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			t.Cleanup(started.Stop)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			var wantCalls []continueCall
			if test.started {
				wantCalls = []continueCall{{folder: workFolder, sessionID: conversationID, prompted: true}}
			}

			answer := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() != ""
			})

			if got := continuer.started(); !reflect.DeepEqual(got, wantCalls) {
				t.Fatalf("continue calls = %v, want %v: the folder where the desk session ran", got, wantCalls)
			}

			if !test.started && !strings.Contains(answer.text(), folderGoneText(workFolder)) {
				t.Fatalf("answer = %q, want the folder-gone answer for %s", answer.text(), workFolder)
			}
		})
	}
}

func TestInAnEndedTopicTheCommandListStartsNothingAndADoubleSlashNameRuns(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskAlive:    deskAlways, DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{deskFolder: {
				Group: store.Group{ChannelID: 701, AccessHash: 0, BotAdded: true}, Linked: true,
			}}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusEnded, StartedAt: time.Now(),
				EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
				WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
					Mode: "", Branch: "",
				},
			}},
		},
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, err: nil, session: nil}
	current.startContinued = continuer.start

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+commandsNeedRunning+noticeClose
	})

	if len(continuer.started()) != 0 || len(current.live) != 0 {
		t.Fatalf("calls = %+v, want no session", continuer.started())
	}

	session := &fakeSession{
		mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: nil,
	}
	continuer.session = session

	t.Cleanup(session.Stop)

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: escapedList, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	if got := session.texts(); !slices.Equal(got, []string{listCommand}) {
		t.Fatalf("sent = %q, want the command of the session", got)
	}
}
