package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func TestDroppedTextNamesTheCountOfWaitingMessages(t *testing.T) {
	t.Parallel()

	got := []string{droppedText(0), droppedText(1), droppedText(3)}
	want := []string{"", " 1 waiting message was not sent.", " 3 waiting messages were not sent."}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("texts = %q, want %q", got, want)
	}
}

var errClosedPipe = errors.New("closed pipe")

func TestOutcomeOfAnUnknownRequestIsTheStopOfTheTurn(t *testing.T) {
	t.Parallel()

	unknown := fmt.Errorf("answer: %w", owned.ErrUnknownRequest)

	if got := outcomeOf(unknown); got != turnStoppedText {
		t.Fatalf("outcomeOf(unknown) = %q, want %q", got, turnStoppedText)
	}

	if got := outcomeOf(errClosedPipe); got != sessionEndedOutcome {
		t.Fatalf("outcomeOf(other) = %q, want %q", got, sessionEndedOutcome)
	}
}

type interruptCountingSession struct {
	*fakeSession

	interrupts int
}

func (s *interruptCountingSession) Interrupt() error {
	s.interrupts++

	return nil
}

func TestTurnWithNoStepThatStopsFailsOrEndsLeavesOnlyTheNote(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		command    string
		result     *owned.Event
		note       string
		interrupts int
	}{
		{
			name: "stopped", command: stopCommandText,
			result: &owned.Event{
				Kind: owned.EventResult, Request: owned.Request{ID: "", Tool: "", Summary: ""},
				Questions: nil, Step: owned.Step{Tool: "", Detail: ""}, Text: "", Failed: false,
				Stopped: true, Arguments: nil,
			},
			note: stoppedText, interrupts: 1,
		},
		{
			name: "failed", command: "",
			result: &owned.Event{
				Kind: owned.EventResult, Request: owned.Request{ID: "", Tool: "", Summary: ""},
				Questions: nil, Step: owned.Step{Tool: "", Detail: ""}, Text: "Boom", Failed: true,
				Stopped: false, Arguments: nil,
			},
			note: "Error: Boom", interrupts: 0,
		},
		{
			name: "ended", command: "/" + commandClose, result: nil,
			note: sessionEndedReason, interrupts: 0,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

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
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
						ID: "tgc-no-step", Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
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
					Folders: 10, KeepDays: 14, KeepForever: false, OpensDesktopApp: false,
					VoiceAnswers: false, ReadableTitles: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, SettingsFiles: absentSettingsFiles{}, AssistantFolder: "",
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

			session := &interruptCountingSession{
				fakeSession: &fakeSession{
					mutex: sync.Mutex{}, id: "tgc-no-step", pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: nil,
				},
				interrupts: 0,
			}

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}
			live := current.adopt(topic, session, true)
			current.prompt(live, 0, plainPrompt("hello"))

			if testCase.command != "" {
				current.handleTopicMessage(runCtx, live, bot.Message{
					ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: testCase.command, Caption: "",
					AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				}, strings.TrimPrefix(testCase.command, "/"), true)
			}

			if testCase.result != nil {
				current.finishTurn(runCtx, live, *testCase.result)
			}

			current.sendNotice(topic, "after the turn")

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+"after the turn"+noticeClose
			})

			calls := append(fake.all(methodSendMessage), fake.all("editMessageText")...)
			noted := slices.ContainsFunc(calls, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), noticeOpen+testCase.note)
			})
			progressed := slices.ContainsFunc(calls, func(call telegramCall) bool {
				return strings.Contains(call.text(), " steps · ")
			})

			if !noted || progressed || session.interrupts != testCase.interrupts {
				t.Fatalf("noted = %v, progressed = %v, interrupts = %d, want only the note %q",
					noted, progressed, session.interrupts, testCase.note)
			}
		})
	}
}
