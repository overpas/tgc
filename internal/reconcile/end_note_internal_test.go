package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func TestEndNotesOfferTheContinuationFromTelegram(t *testing.T) {
	t.Parallel()

	day := time.Now().AddDate(0, 0, 14).Format("2 Jan")

	tests := []struct {
		name string
		desk bool
		want string
	}{
		{
			name: "session of tgc", desk: false,
			want: "Session ended. This topic will be deleted on " + day + ". " +
				"To continue at the desk: cd '/work/app' &amp;&amp; claude --resume local_x. " +
				"Or write here to continue it from Telegram.",
		},
		{
			name: "desk session", desk: true,
			want: "The session ended at the desk. This topic will be deleted on " + day + ". " +
				"Write here to continue it from Telegram.",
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
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: "Fix build", Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: true,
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
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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
				current.desks.sessions[deskKey] = newDeskSession(*current.record(deskKey))

				current.handleDeskEvent(t.Context(), attached.Event{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
					Kind: attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
					Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
					Notice: attached.Notice{Line: "", Detail: ""},
				})
			} else {
				current.endRecorded(deskChat, deskThread, deskKey, "Session ended.", nil)
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread && call.text() == noticeOpen+test.want+noticeClose
			})
		})
	}
}
