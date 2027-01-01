package reconcile

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	tapFirst            = "settings-tap-1"
	tapSecond           = "settings-tap-2"
	tapThird            = "settings-tap-3"
	settingsCommandText = "/settings"
	editMessageMethod   = "editMessageText"
	answerMethod        = "answerCallbackQuery"
	keepDaysName        = "keep-days"
	otherChatID         = 777
	stopCommandText     = "/stop"
	settingsListText    = "Settings\nfolders: 10\nkeep-days: 14\n" +
		"open-at-desk: terminal\nreadable-titles: on\nvoice-answers: off"
	keepDaysValues  = "keep-days: 14\nTap a value or send a whole number from 1 to 365, or never."
	keepDaysBadText = `keep-days must be a whole number from 1 to 365, or never, not "400"`
	keepDaysChanged = "keep-days: 45."
	defaultContent  = "folders: 10\nkeep-days: 14\n"
)

type fakeSettingsFiles struct {
	mutex   sync.Mutex
	content string
	changes [][2]string
}

func (f *fakeSettingsFiles) SettingsContent() (string, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return f.content, nil
}

func (f *fakeSettingsFiles) ChangeSetting(name, value string) (store.SettingLine, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	next := name + ": " + value + "\n"

	_, err := store.ChoicesOf(name)
	if err == nil {
		_, err = store.ReadSettings(next)
	}

	if err != nil {
		return store.SettingLine{Name: "", Value: ""}, fmt.Errorf("check the setting: %w", err)
	}

	f.changes = append(f.changes, [2]string{name, value})
	f.content = next

	return store.SettingLine{Name: name, Value: value}, nil
}

func (f *fakeSettingsFiles) replace(content string) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.content = content
}

func (f *fakeSettingsFiles) changed() [][2]string {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return slices.Clone(f.changes)
}

func TestReloadAppliesAChangedFileAndKeepsTheValuesOfABadOne(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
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

	files.replace("folders: 2\n")
	current.reloadSettings()

	if got := current.settings.inUse; got.Folders != 2 || got.KeepDays != 14 {
		t.Fatalf("settings after a good change = %+v, want folders 2", got)
	}

	files.replace("folders: 500\n")
	current.reloadSettings()
	current.reloadSettings()

	if got := current.settings.inUse; got.Folders != 2 {
		t.Fatalf("settings after a bad change = %+v, want the old values", got)
	}

	files.replace("keep-days: 400\n")
	current.reloadSettings()

	current.sendNotice(current.mainTopic(), "marker")

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "marker")
	})

	sent := fake.all(methodSendMessage)
	notices := make([]string, 0, len(sent))

	for _, call := range sent {
		notices = append(notices, call.text())
	}

	if len(notices) != 3 ||
		!strings.Contains(notices[0], `folders must be a whole number from 1 to 100, not "500"`) ||
		!strings.Contains(notices[1], keepDaysBadText) {
		t.Fatalf("notices = %q, want one for each bad content and the marker", notices)
	}
}

func TestSettingsCommandListsTheSettingsAndATapChangesAValueAtOnce(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	shown := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == settingsListText
	})

	if got := shown.buttons(); len(got) != 5 || got["folders"] == "" || got[keepDaysName] == "" ||
		got["open-at-desk"] == "" || got["readable-titles"] == "" || got["voice-answers"] == "" {
		t.Fatalf("list buttons = %v, want one button for each setting", got)
	}

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: ownerChatID, ThreadID: 0, MessageID: 0,
		Data: shown.buttons()[keepDaysName],
	})

	values := fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == keepDaysValues
	})

	wantLabels := []string{"7", checkMark + "14", "30", "90", "never", settingsCancelButton}

	for _, label := range wantLabels {
		if values.buttons()[label] == "" {
			t.Fatalf("value buttons = %v, want %q among them", values.buttons(), label)
		}
	}

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapSecond, ChatID: ownerChatID, ThreadID: 0, MessageID: 0, Data: values.buttons()["30"],
	})

	fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == "keep-days: 30."
	})

	if got := files.changed(); !slices.Equal(got, [][2]string{{keepDaysName, "30"}}) ||
		current.settings.inUse.KeepDays != 30 {
		t.Fatalf("changes = %v, keep days = %d, want 30 written and used at once",
			got, current.settings.inUse.KeepDays)
	}

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapThird, ChatID: ownerChatID, ThreadID: 0, MessageID: 0, Data: values.buttons()["90"],
	})

	fake.waitFor(t, answerMethod, func(call telegramCall) bool {
		return call.text() == choiceClosedText
	})

	if got := files.changed(); len(got) != 1 {
		t.Fatalf("changes = %v, want no change from a tap on a closed message", got)
	}
}

func TestCancelEditsTheSettingsMessageAndAnOldTapAfterARestartIsNoLongerOpen(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}
	options := Options{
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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
		SpeechEngine: nil,
	}
	current := newLoop(options)

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	shown := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == settingsListText
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: ownerChatID, ThreadID: 0, MessageID: 0,
		Data: shown.buttons()[keepDaysName],
	})

	values := fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == keepDaysValues
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapSecond, ChatID: ownerChatID, ThreadID: 0, MessageID: 0,
		Data: values.buttons()[settingsCancelButton],
	})

	fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == "keep-days: 14. Not changed."
	})

	restarted := newLoop(options)

	restarted.sends = current.sends

	restarted.handleCallback(t.Context(), bot.Callback{
		ID: tapThird, ChatID: ownerChatID, ThreadID: 0, MessageID: 0, Data: values.buttons()["30"],
	})

	fake.waitFor(t, answerMethod, func(call telegramCall) bool {
		return call.text() == choiceClosedText
	})

	if got := files.changed(); len(got) != 0 || current.settings.wait != nil {
		t.Fatalf("changes = %v, wait = %v, want no change and no wait", got, current.settings.wait)
	}
}

func TestTypedValueChangesTheSettingAndABadOneKeepsTheWait(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	shown := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == settingsListText
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: ownerChatID, ThreadID: 0, MessageID: 0,
		Data: shown.buttons()[keepDaysName],
	})

	fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == keepDaysValues
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "400", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+keepDaysBadText+noticeClose
	})

	if got := files.changed(); len(got) != 0 || current.settings.wait == nil {
		t.Fatalf("changes = %v, wait = %v, want no change and the wait", got, current.settings.wait)
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: ownerChatID, ThreadID: 0, Text: "45", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+keepDaysChanged+noticeClose
	})
	fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
		return call.text() == keepDaysChanged
	})

	if got := files.changed(); !slices.Equal(got, [][2]string{{keepDaysName, "45"}}) ||
		current.settings.wait != nil || current.settings.inUse.KeepDays != 45 {
		t.Fatalf("changes = %v, wait = %v, want 45 written and no wait", got, current.settings.wait)
	}
}

func TestTheWaitForAValueEndsAndTextGetsTheHelpAnswer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message *bot.Message
		tapData string
	}{
		{
			name: "a command",
			message: &bot.Message{
				ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "/list", Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			},
			tapData: "",
		},
		{
			name: "a message with no text",
			message: &bot.Message{
				ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "", Caption: "a picture",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			},
			tapData: "",
		},
		{
			name: "a command in another chat",
			message: &bot.Message{
				ID: 12, ChatID: otherChatID, ThreadID: 0, Text: stopCommandText, Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			},
			tapData: "",
		},
		{name: "a tap on another button", message: nil, tapData: "zz"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: files,
				SpeechEngine: nil,
			})

			assistant := &fakeAssistant{
				mutex: sync.Mutex{}, pid: 0, events: make(chan owned.Event), closed: sync.Once{},
				sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
			}
			current.startAssistant = func(
				context.Context, string, string, owned.AssistantSpec,
			) startedAssistant {
				return startedAssistant{session: assistant, err: nil}
			}

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			shown := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == settingsListText
			})

			current.handleCallback(t.Context(), bot.Callback{
				ID: tapFirst, ChatID: ownerChatID, ThreadID: 0, MessageID: 0,
				Data: shown.buttons()[keepDaysName],
			})

			fake.waitFor(t, editMessageMethod, func(call telegramCall) bool {
				return call.text() == keepDaysValues
			})

			if test.message != nil {
				current.handleMessage(t.Context(), *test.message)
			} else {
				current.handleCallback(t.Context(), bot.Callback{
					ID: tapSecond, ChatID: ownerChatID, ThreadID: 0, MessageID: 0, Data: test.tapData,
				})
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 13, ChatID: ownerChatID, ThreadID: 0, Text: "45", Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			sent := assistant.sentTexts()

			if len(sent) == 0 || sent[0] != "45" {
				t.Fatalf("assistant got %v, want the text 45", sent)
			}

			if got := files.changed(); len(got) != 0 || current.settings.wait != nil {
				t.Fatalf("changes = %v, wait = %v, want no change and no wait", got, current.settings.wait)
			}
		})
	}
}

func TestSettingsCommandWithWordsChangesAtOnceOrShowsTheValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		text        string
		wantNotice  string
		wantValues  string
		wantWait    string
		wantChanges [][2]string
	}{
		{
			name: "name and value", text: "/settings keep-days 45", wantNotice: keepDaysChanged,
			wantValues: "", wantWait: "", wantChanges: [][2]string{{keepDaysName, "45"}},
		},
		{
			name: "bad value", text: "/settings keep-days 400", wantNotice: keepDaysBadText,
			wantValues: "", wantWait: "", wantChanges: nil,
		},
		{
			name: "unknown name", text: "/settings nope 1", wantNotice: `unknown setting "nope". ` +
				"The settings are folders, keep-days, open-at-desk, readable-titles, voice-answers",
			wantValues: "", wantWait: "", wantChanges: nil,
		},
		{
			name: "too many words", text: "/settings keep-days 1 2", wantNotice: settingsUsageText,
			wantValues: "", wantWait: "", wantChanges: nil,
		},
		{
			name: "name only", text: "/settings keep-days", wantNotice: "", wantValues: keepDaysValues,
			wantWait: keepDaysName, wantChanges: nil,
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

			files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: files,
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

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: test.text, Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			want := test.wantValues

			if test.wantNotice != "" {
				want = noticeOpen + test.wantNotice + noticeClose
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == want
			})

			if got := files.changed(); !slices.Equal(got, test.wantChanges) {
				t.Fatalf("changes = %v, want %v", got, test.wantChanges)
			}

			gotWait := ""
			if current.settings.wait != nil {
				gotWait = current.settings.wait.name
			}

			if gotWait != test.wantWait {
				t.Fatalf("wait = %q, want %q", gotWait, test.wantWait)
			}
		})
	}
}

func TestSettingsCommandInAProjectGroupSendsTheOwnerToTheMainChat(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
				filesProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "/settings keep-days 45", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+settingsMainOnlyText+noticeClose && call.thread() == deskThread
	})

	if got := files.changed(); len(got) != 0 {
		t.Fatalf("changes = %v, want no change from a group", got)
	}
}

func TestTheCommandMenuOfThePrivateChatHoldsSettings(t *testing.T) {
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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.setCommands(t.Context())

	menu := fake.waitFor(t, "setMyCommands", func(call telegramCall) bool {
		scope, _ := call.params["scope"].(map[string]any)

		return scope["type"] == "all_private_chats"
	})

	listed, _ := menu.params["commands"].([]any)
	names := make([]string, 0, len(listed))

	for _, item := range listed {
		command, _ := item.(map[string]any)
		name, _ := command["command"].(string)
		names = append(names, name)
	}

	if !slices.Equal(names, []string{"new", "list", "settings", commandModel}) {
		t.Fatalf("private commands = %v, want new, list, settings and model", names)
	}
}

func TestTheFirstReloadAppliesAFileThatDiffersFromTheStartingSettings(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: "keep-days: 30\n", changes: nil}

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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
		SpeechEngine: nil,
	})

	current.reloadSettings()

	if got := current.settings.inUse.KeepDays; got != 30 {
		t.Fatalf("keep-days after the first reload = %d, want 30", got)
	}
}

func TestANewSettingsMessageClosesTheOlderOne(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}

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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: files,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	shown := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == settingsListText
	})
	first := shown.buttons()[keepDaysName]

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: settingsCommandText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: ownerChatID, ThreadID: 0, MessageID: 0, Data: first,
	})

	fake.waitFor(t, answerMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), choiceClosedText)
	})
}
