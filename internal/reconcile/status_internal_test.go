package reconcile

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	methodPinMessage = "pinChatMessage"
	methodDeletion   = "deleteMessage"
	statusChat       = int64(-1000000000200)
	statusThread     = int64(5)
	statusModel      = "Opus 5.6"
	fullStatus       = "Opus 5.6 · high · Auto · fix-auth"
	statusMarker     = "marker"
	statusSessionID  = "s1"
	statusTopicName  = "Work"
	highLevel        = "high"
	autoName         = "Auto"
	planName         = "Plan"
	defaultName      = "Default"
	autoStatus       = "Opus 5.6 · high · Auto"
)

type changingSession struct {
	*fakeSession
}

func (s changingSession) Match(_ owned.Setting, name string) (string, bool) {
	return name, true
}

func (s changingSession) Change(_ owned.Setting, key string) (string, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.status = &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: key}

	return key, nil
}

func (s changingSession) ApprovePlan(string) (string, error) {
	_, err := s.Change(owned.SettingMode, defaultName)

	return defaultName, err
}

func TestStatusMessageIsPinnedSilentlyAndLeavesOutWhatIsNotKnown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status owned.SettingLabels
		branch string
		want   string
	}{
		{
			name:   "all values",
			status: owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
			branch: "fix-auth", want: fullStatus,
		},
		{
			name:   "no effort",
			status: owned.SettingLabels{Model: "Haiku 4.5", Effort: "", Mode: planName},
			branch: "main", want: "Haiku 4.5 · Plan · main",
		},
		{
			name:   "no branch",
			status: owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
			branch: ".invalid", want: autoStatus,
		},
		{
			name:   "only the branch",
			status: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			branch: "a<b>&c", want: "a<b>&c",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder := t.TempDir()

			err := os.Mkdir(filepath.Join(folder, ".git"), 0o750)
			if err == nil {
				err = os.WriteFile(
					filepath.Join(folder, ".git", "HEAD"),
					[]byte("ref: refs/heads/"+test.branch+"\n"), 0o600,
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: statusSessionID, Folder: folder, ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				Home: folder, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
				status: &test.status,
			}
			current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, session, true)

			current.refreshStatusLines()

			deadline := time.After(waitForFinish)

			for len(fake.all(methodPinMessage)) == 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(10 * time.Millisecond):
				case <-deadline:
					t.Fatalf("no pin; calls: %+v", fake.all(methodSendMessage))
				}
			}

			current.refreshStatusLines()

			sent := fake.all(methodSendMessage)
			pins := fake.all(methodPinMessage)

			if len(sent) != 1 || sent[0].text() != test.want || sent[0].thread() != statusThread ||
				sent[0].params["disable_notification"] != true || sent[0].params["parse_mode"] != nil {
				t.Fatalf("sent = %+v, want one silent status %q", sent, test.want)
			}

			if len(pins) != 1 || pins[0].params["message_id"] != float64(101) ||
				pins[0].params["disable_notification"] != true || len(fake.all(methodEdit)) != 0 {
				t.Fatalf("pins = %+v, want one silent pin of the status", pins)
			}

			line := current.record(statusSessionID).StatusLine
			if line.MessageID != 101 || line.ShownText != test.want {
				t.Fatalf("status line = %+v", line)
			}
		})
	}
}

func TestStatusMessageShowsAChangeOfACommandAndOfAnApprovedPlanInTheSameMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		act  func(t *testing.T, current *loop, live *liveSession)
		want string
	}{
		{
			name: "a mode command",
			act: func(t *testing.T, current *loop, _ *liveSession) {
				t.Helper()

				current.handleMessage(t.Context(), bot.Message{
					ID: 4, ChatID: statusChat, ThreadID: statusThread, Text: "/mode Plan",
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: true, TopicName: "",
				})
			},
			want: "Opus 5.6 · high · Plan",
		},
		{
			name: "an approved plan",
			act: func(t *testing.T, current *loop, live *liveSession) {
				t.Helper()

				current.askPlan(live, owned.Event{
					Kind: owned.EventPlan, Text: "Do it", Failed: false, Stopped: false,
					Request: owned.Request{ID: "r1", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
				})

				for _, asked := range current.plans {
					current.approvePlan(asked)
				}
			},
			want: "Opus 5.6 · high · Default",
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

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 70, PinRequested: true, ShownText: autoStatus, Model: statusModel,
							Effort: highLevel, Mode: autoName, Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			session := changingSession{fakeSession: &fakeSession{
				mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
				status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
			}}
			live := current.adopt(
				topicKey{chatID: statusChat, threadID: statusThread}, session, true,
			)

			current.refreshStatusLines()
			test.act(t, current, live)

			edit := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
				return call.text() == test.want
			})

			if edit.params["message_id"] != float64(70) || len(fake.all(methodPinMessage)) != 0 ||
				slices.ContainsFunc(fake.all(methodSendMessage), func(call telegramCall) bool {
					return strings.HasPrefix(call.text(), statusModel)
				}) {
				t.Fatalf("edit = %+v, want the stored message and no new one", edit)
			}
		})
	}
}

func TestStatusOfADeskEventKeepsTheLastKnownValuesAndEditsOnlyOnAChange(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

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
				ID: deskKey, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: "Desk work", Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: true, ConversationID: statusSessionID, StartID: "", FreshConversation: false,
				WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 70, PinRequested: true, ShownText: autoStatus, Model: statusModel,
					Effort: highLevel, Mode: autoName, Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

	current.recoverDesks(t.Context())
	current.refreshStatusLines()

	for _, labels := range []owned.SettingLabels{
		{Model: "", Effort: "", Mode: ""},
		{Model: statusModel, Effort: highLevel, Mode: autoName},
		{Model: "Haiku 4.5", Effort: "", Mode: ""},
	} {
		current.handleListed(t.Context(), attached.Event{
			Questions: nil, Dialog: nil, SettingLabels: labels,
			Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Kind: attached.EventListed, Key: deskKey, SessionID: statusSessionID, Folder: "",
			Name: "", ProcessID: 0, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.text() == "Haiku 4.5 · Auto"
	})

	edits := fake.all(methodEdit)

	if len(edits) != 1 || len(fake.all(methodPinMessage)) != 0 {
		t.Fatalf("edits = %+v, want one edit and no pin", edits)
	}
}

func TestStatusMessageThatTheOwnerDeletedIsNotMadeAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest,
		description: "Bad Request: message to edit not found",
		refuses:     func(method string, _ map[string]any) bool { return method == methodEdit },
	})

	t.Cleanup(fake.server.Close)

	var reports strings.Builder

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
				ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 70, PinRequested: true, ShownText: autoStatus, Model: statusModel,
					Effort: highLevel, Mode: autoName, Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: &reports, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	session := &fakeSession{
		mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: &owned.SettingLabels{Model: statusModel, Effort: "low", Mode: autoName},
	}
	current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, session, true)
	current.refreshStatusLines()

	current.handleMessage(t.Context(), bot.Message{
		ID: 4, ChatID: statusChat, ThreadID: statusThread, Text: "/status",
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: true, TopicName: "",
	})

	answer := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Opus 5.6 · low · Auto")
	})

	current.sends.Close()
	running.Wait()
	stop()

	if answer.thread() != statusThread || len(fake.all(methodSendMessage)) != 1 ||
		len(fake.all(methodPinMessage)) != 0 {
		t.Fatalf("sends = %+v, want only the answer to /status", fake.all(methodSendMessage))
	}
}

func TestStatusCommandAnswersForEachKindOfSession(t *testing.T) {
	t.Parallel()

	known := store.StatusLine{
		MessageID: 70, PinRequested: true, ShownText: fullStatus, Model: statusModel, Effort: highLevel,
		Mode: autoName, Branch: "fix-auth",
	}

	tests := []struct {
		name   string
		status store.SessionStatus
		desk   bool
		live   bool
		line   store.StatusLine
		want   string
	}{
		{
			name: "running", status: store.StatusOpen, desk: false, live: true,
			line: known, want: "Opus 5.6 · low · Plan",
		},
		{
			name: "desk", status: store.StatusOpen, desk: true, live: false,
			line: known, want: autoStatus,
		},
		{
			name: "paused", status: store.StatusPaused, desk: false, live: false,
			line: known, want: fullStatus,
		},
		{
			name: "ended by tgc", status: store.StatusEnded, desk: false, live: false,
			line: known, want: fullStatus,
		},
		{
			name: "ended at the desk", status: store.StatusEnded, desk: true, live: false,
			line: known, want: fullStatus,
		},
		{
			name: "no known value", status: store.StatusPaused, desk: false, live: false,
			line: store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			}, want: unknownStatusText,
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

			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: nil, err: nil}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false,
					Projects: map[string]store.Project{deskFolder: {
						Group: store.Group{ChannelID: 200, AccessHash: 1, BotAdded: true}, Linked: true,
					}},
					Sessions: []store.Session{{
						ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: test.status, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: test.desk, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: test.line,
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			if test.desk && test.status == store.StatusOpen {
				current.recoverDesks(t.Context())
			}

			if test.live {
				session := &fakeSession{
					mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: &owned.SettingLabels{Model: statusModel, Effort: "low", Mode: planName},
				}
				current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, session, true)
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 4, ChatID: statusChat, ThreadID: statusThread, Text: "/status@tgc_x_bot",
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: true, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == statusThread && call.text() == noticeOpen+test.want+noticeClose
			})

			if len(continuer.started()) != 0 {
				t.Fatalf("started = %+v, want no start", continuer.started())
			}
		})
	}
}

func TestStatusOfANewSessionComesBeforeItsFirstMessage(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startNew = func(_ context.Context, _, sessionID string) startedSession {
		return startedSession{session: &fakeSession{
			mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
		}, err: nil}
	}

	current.openQueue()

	_, err := current.launchSession(t.Context(), newRecord(
		statusSessionID, "/work/app",
		topicKey{chatID: statusChat, threadID: statusThread}, statusTopicName,
	))

	current.sendNotice(topicKey{chatID: statusChat, threadID: statusThread}, statusMarker)

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+statusMarker+noticeClose
	})

	sent := fake.all(methodSendMessage)

	if err != nil || len(sent) != 3 || sent[0].text() != autoStatus ||
		sent[1].text() != noticeOpen+"Session in /work/app.\n"+
			"Write a message here to talk to the session."+noticeClose {
		t.Fatalf("launch = %v, sends = %+v, want the status first", err, sent)
	}
}

func TestEndedAndPausedSessionsGetNoStatusMessage(t *testing.T) {
	t.Parallel()

	for _, status := range []store.SessionStatus{store.StatusPaused, store.StatusEnded} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: status, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.openQueue()

			current.refreshStatusLines()

			none := store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "",
				Branch: "",
			}
			if len(current.statuses.messages) != 0 ||
				current.record(statusSessionID).StatusLine != none {
				t.Fatalf("statuses = %+v, want none", current.statuses.messages)
			}
		})
	}
}

func TestOnlyTheLineOfThePinOfAStatusMessageIsDeleted(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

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
				ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: statusTopicName, Status: store.StatusPaused, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 70, PinRequested: true, ShownText: statusModel, Model: statusModel,
					Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

	for _, line := range []bot.PinLine{
		{ChatID: statusChat, MessageID: 80, PinnedID: 71},
		{ChatID: -1, MessageID: 81, PinnedID: 70},
		{ChatID: statusChat, MessageID: 82, PinnedID: 70},
	} {
		current.handleUpdate(t.Context(), bot.Update{
			PinLine: &line, Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil,
		})
	}

	fake.waitFor(t, methodDeletion, func(call telegramCall) bool {
		return call.params["message_id"] == float64(82)
	})

	if deleted := fake.all(methodDeletion); len(deleted) != 1 {
		t.Fatalf("deletions = %+v, want only the line of the status", deleted)
	}
}

func TestASessionThatStartsAgainEditsItsStatusMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		status         store.SessionStatus
		desk           bool
		conversationID string
	}{
		{name: "paused", status: store.StatusPaused, desk: false, conversationID: ""},
		{name: "ended", status: store.StatusEnded, desk: false, conversationID: ""},
		{
			name: "ended at the desk", status: store.StatusEnded, desk: true,
			conversationID: statusSessionID,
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

			continuer := &fakeContinuer{
				mutex: sync.Mutex{}, calls: nil, err: nil,
				session: &fakeSession{
					mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: planName},
				},
			}
			folder := t.TempDir()

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false,
					Projects: map[string]store.Project{folder: {
						Group: store.Group{ChannelID: 200, AccessHash: 1, BotAdded: true}, Linked: true,
					}},
					Sessions: []store.Session{{
						ID: statusSessionID, Folder: folder, ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: test.status, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: test.desk, ConversationID: test.conversationID, StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 70, PinRequested: true, ShownText: autoStatus, Model: statusModel,
							Effort: highLevel, Mode: autoName, Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: folder, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleMessage(t.Context(), bot.Message{
				ID: 4, ChatID: statusChat, ThreadID: statusThread, Text: goOnText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: true, TopicName: "",
			})

			edit := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
				return call.text() == "Opus 5.6 · high · Plan"
			})

			if edit.params["message_id"] != float64(70) || len(fake.all(methodPinMessage)) != 0 {
				t.Fatalf("edit = %+v, want the stored message with no new pin", edit)
			}
		})
	}
}

func TestStoredStatusMessageWithNoRequestedPinIsPinnedOneTime(t *testing.T) {
	t.Parallel()

	for _, desk := range []bool{false, true} {
		t.Run(map[bool]string{false: "live session", true: "desk session"}[desk], func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := statusSessionID
			if desk {
				sessionID = deskKey
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: sessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: desk, ConversationID: statusSessionID, StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 70, PinRequested: false, ShownText: autoStatus, Model: statusModel,
							Effort: highLevel, Mode: autoName, Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			if desk {
				current.recoverDesks(t.Context())
			} else {
				current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
					mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
				}, true)
			}

			current.refreshStatusLines()
			current.refreshStatusLines()

			current.sends.Close()
			running.Wait()
			current.applyStatusResults()

			pins := fake.all(methodPinMessage)

			if len(pins) != 1 || pins[0].params["message_id"] != float64(70) ||
				len(fake.all(methodSendMessage)) != 0 || !current.record(sessionID).StatusLine.PinRequested {
				t.Fatalf("pins = %+v, want one pin of the stored message", pins)
			}
		})
	}
}

func TestStatusMessageThatArrivesWhileTgcStopsHasNoRequestedPin(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	var saved store.State

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(state store.State) error {
			saved = state

			return nil
		},
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()
	current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
		mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
	}, true)
	current.refreshStatusLines()

	sendCtx, stopSending := context.WithCancel(context.Background())

	current.sending.Go(func() { current.sends.Run(sendCtx) })

	current.shutdown(t.Context(), stopSending)

	line := saved.Sessions[0].StatusLine
	if line.MessageID != 101 || line.PinRequested ||
		len(fake.all(methodPinMessage)) != 0 {
		t.Fatalf("saved status line = %+v, want a stored message with no requested pin", line)
	}
}

func TestStatusShowsTheBranchOfTheFolderInTheLiveRecord(t *testing.T) {
	t.Parallel()

	const processID = 4242

	tests := []struct {
		name     string
		desk     bool
		recorded bool
		want     string
	}{
		{name: "a session that tgc runs", desk: false, recorded: true, want: fullStatus},
		{name: "a desk session", desk: true, recorded: true, want: fullStatus},
		{name: "no live record", desk: false, recorded: false, want: autoStatus + " · main"},
		{name: "a desk with no live record", desk: true, recorded: false, want: autoStatus + " · main"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			folder := filepath.Join(home, "app")
			worktree := filepath.Join(home, "app-fix")
			gitFolder := filepath.Join(folder, ".git", "worktrees", "app-fix")
			records := filepath.Join(home, ".claude", "sessions")

			for _, created := range []string{gitFolder, worktree, records} {
				err := os.MkdirAll(created, 0o750)
				if err != nil {
					t.Fatal(err)
				}
			}

			files := map[string]string{
				filepath.Join(folder, ".git", "HEAD"): "ref: refs/heads/main\n",
				filepath.Join(gitFolder, "HEAD"):      "ref: refs/heads/fix-auth\n",
				filepath.Join(worktree, ".git"):       "gitdir: " + gitFolder + "\n",
			}
			if test.recorded {
				files[filepath.Join(records, "4242.json")] = `{"pid":4242,"cwd":"` + worktree + `"}`
			}

			for path, content := range files {
				err := os.WriteFile(path, []byte(content), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			sessionID := statusSessionID
			if test.desk {
				sessionID = deskKey
			}

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: sessionID, Folder: folder, ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: processID, ProgressMessageID: 0, Prompted: true,
						Desk: test.desk, ConversationID: statusSessionID, StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: statusModel,
							Effort: highLevel, Mode: autoName, Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			if test.desk {
				current.recoverDesks(t.Context())
			} else {
				current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
					mutex: sync.Mutex{}, id: sessionID, pid: processID, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
				}, true)
			}

			current.refreshStatusLines()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == test.want
			})
		})
	}
}

func TestTheStatusMessageStaysWhenItsSessionEnds(t *testing.T) {
	t.Parallel()

	for _, desk := range []bool{false, true} {
		t.Run(map[bool]string{false: "run by tgc", true: "at the desk"}[desk], func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := statusSessionID
			if desk {
				sessionID = deskKey
			}

			stored := store.StatusLine{
				MessageID: 70, PinRequested: true, ShownText: autoStatus, Model: statusModel,
				Effort: highLevel, Mode: autoName, Branch: "",
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0,
					Group:               store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked:          false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: sessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
						TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: desk, ConversationID: statusSessionID, StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: stored,
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			if desk {
				current.recoverDesks(t.Context())
				current.handleDeskEvent(t.Context(), attached.Event{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
					Kind: attached.EventEnd, Key: deskKey, SessionID: statusSessionID, Folder: "",
					Name: "", ProcessID: 0, Text: "", Step: attached.Step{Tool: "", Detail: ""},
					Notice: attached.Notice{Line: "", Detail: ""},
				})
			} else {
				current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
					mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
				}, true)
				current.closeSession(
					current.live[topicKey{chatID: statusChat, threadID: statusThread}],
					"Session stopped.", nil,
				)
			}

			current.refreshStatusLines()

			current.sends.Close()
			running.Wait()

			found := current.record(sessionID)
			if found.Status != store.StatusEnded || found.StatusLine != stored {
				t.Fatalf("record = %+v, want an ended session with its status line", found)
			}

			if len(fake.all(methodDeletion)) != 0 || len(fake.all(methodEdit)) != 0 ||
				len(fake.all(methodPinMessage)) != 0 {
				t.Fatalf("calls = %+v, want the status message left as it is", fake.calls)
			}
		})
	}
}

func TestPinThatStillWaitsWhenTgcStopsIsNotRequested(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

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
				ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 70, PinRequested: false, ShownText: autoStatus, Model: statusModel,
					Effort: highLevel, Mode: autoName, Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	for range 25 {
		current.sendNotice(topicKey{chatID: statusChat, threadID: statusThread}, statusMarker)
	}

	current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
		mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
	}, true)
	current.refreshStatusLines()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	deadline := time.After(waitForFinish)

	for len(fake.all(methodSendMessage)) < 20 {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("sends = %d, want the limit of the group", len(fake.all(methodSendMessage)))
		}
	}

	current.sends.Close()
	stop()
	running.Wait()

	current.applyStatusResults()

	line := current.record(statusSessionID).StatusLine
	if line.PinRequested || len(fake.all(methodPinMessage)) != 0 {
		t.Fatalf("status line = %+v, want no requested pin", line)
	}
}

func TestPinThatTelegramRefusesIsNotRequestedAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}

	var pins atomic.Int64

	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest,
		description: "Bad Request: not enough rights to manage pinned messages",
		refuses: func(method string, _ map[string]any) bool {
			if method != methodPinMessage {
				return false
			}

			pins.Add(1)

			return true
		},
	})

	t.Cleanup(fake.server.Close)

	var reports strings.Builder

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
				ID: statusSessionID, Folder: "", ChatID: statusChat, ThreadID: statusThread,
				TopicName: statusTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 70, PinRequested: false, ShownText: autoStatus, Model: statusModel,
					Effort: highLevel, Mode: autoName, Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: &reports, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

	current.adopt(topicKey{chatID: statusChat, threadID: statusThread}, &fakeSession{
		mutex: sync.Mutex{}, id: statusSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: &owned.SettingLabels{Model: statusModel, Effort: highLevel, Mode: autoName},
	}, true)
	current.refreshStatusLines()

	select {
	case call := <-current.calls:
		call()
	case <-time.After(waitForFinish):
		t.Fatal("no result of the pin")
	}

	current.refreshStatusLines()

	current.sends.Close()
	running.Wait()
	current.applyStatusResults()

	line := current.record(statusSessionID).StatusLine
	if pins.Load() != 1 || !line.PinRequested ||
		!strings.Contains(reports.String(), "not enough rights to manage pinned messages") {
		t.Fatalf("pins = %d, status line = %+v, reports = %q, want one reported try",
			pins.Load(), line, reports.String())
	}
}
