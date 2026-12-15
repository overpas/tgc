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
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	questionRequest = "q1"
	planRequest     = "pl1"
	planBody        = "Do it"
	typedChange     = "Use Go."
	toolQuestion    = "AskUserQuestion"
	toolPlan        = "ExitPlanMode"
	updateMethod    = "editMessageText"
	callbackMethod  = "answerCallbackQuery"
	workingProgress = "Working"
	waitingProgress = "Waits for you"
	flavorHeader    = "Flavor"
	flavorText      = "Which flavor?"
	toppingHeader   = "Toppings"
	toppingText     = "Which toppings?"
	askedBoth       = "Claude asked\n\nFlavor: Sweet\nToppings: Nuts"
	autoMode        = "Accept edits"
	sweetOption     = "Sweet"
	sourOption      = "Sour"
	nutsOption      = "Nuts"
	seedsOption     = "Seeds"
	mildText        = "mild"
	sharpText       = "sharp"
	tapFirst        = "tap-1"
	tapSecond       = "tap-2"
	tapThird        = "tap-3"
	tapFourth       = "tap-4"
)

func TestDeskQuestionShowsButtonsAndGivesTheTapsToTheDriver(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	var (
		answered []string
		approved []string
		revised  []string
		released []string
	)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			answered = append(answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			approved = append(approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: []owned.Question{
			{
				Header: flavorHeader, Text: flavorText, Multi: false,
				Options: []owned.Option{
					{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
				},
			},
			{
				Header: toppingHeader, Text: toppingText, Multi: true,
				Options: []owned.Option{
					{Label: nutsOption, Description: ""}, {Label: seedsOption, Description: ""},
				},
			},
		}, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventQuestion, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolQuestion, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Claude asks · 1 of 2")
	})

	buttons := map[string]string{}
	markup, _ := sent.params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)

	for _, row := range rows {
		cells, _ := row.([]any)

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			label, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			buttons[label] = data
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), waitingProgress)
	})

	prefix := strings.TrimSuffix(buttons[sweetOption], "0:0")

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: buttons[sweetOption],
	})
	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Claude asks · 2 of 2\n\nFlavor: Sweet")
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapSecond, ChatID: deskChat, ThreadID: deskThread, Data: prefix + "1:0",
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: tapThird, ChatID: deskChat, ThreadID: deskThread, Data: prefix + "1:d",
	})
	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return call.text() == askedBoth
	})
	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingProgress)
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFourth, ChatID: deskChat, ThreadID: deskThread, Data: buttons[sweetOption],
	})
	fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
		return call.text() == questionClosed
	})

	if !slices.Equal(answered, []string{"q1[[Sweet] [Nuts]]"}) || len(released) != 0 ||
		len(approved) != 0 || len(revised) != 0 || len(current.desks.requests) != 0 ||
		len(port.taken()) != 0 {
		t.Fatalf("answered = %v, released = %v", answered, released)
	}
}

func TestDeskPlanApprovalShowsTheModeThatTheEventAfterThePlanGives(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	var (
		answered []string
		approved []string
		revised  []string
		released []string
	)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			answered = append(answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			approved = append(approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventPlan, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: planBody,
		Step:   attached.Step{Tool: toolPlan, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), planBody) && call.params["disable_notification"] != true
	})

	buttons := map[string]string{}
	markup, _ := sent.params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)

	for _, row := range rows {
		cells, _ := row.([]any)

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			label, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			buttons[label] = data
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), waitingProgress)
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: buttons[approveButton],
	})
	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingProgress)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil,
		Finished:  &attached.Finished{Kind: attached.FinishedPlan, Answers: nil, Mode: autoMode},
		Busy:      false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "P:a",
		Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolPlan, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasSuffix(call.text(), "Approved. Mode: "+autoMode+".") &&
			strings.Contains(call.text(), planBody)
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapSecond, ChatID: deskChat, ThreadID: deskThread, Data: buttons[approveButton],
	})
	fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
		return call.text() == planClosed
	})

	if !slices.Equal(approved, []string{planRequest}) || len(revised) != 0 || len(answered) != 0 ||
		len(released) != 0 || len(current.plans) != 0 || len(current.desks.requests) != 0 {
		t.Fatalf("approved = %v, revised = %v, released = %v", approved, revised, released)
	}
}

func TestDeskPlanApprovalShowsNoModeWhenNoEventComesInTime(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	var (
		answered []string
		approved []string
		revised  []string
		released []string
	)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			answered = append(answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			approved = append(approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.modeWait = 20 * time.Millisecond

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventPlan, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: planBody,
		Step:   attached.Step{Tool: toolPlan, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), planBody)
	})

	buttons := map[string]string{}
	markup, _ := sent.params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)

	for _, row := range rows {
		cells, _ := row.([]any)

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			label, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			buttons[label] = data
		}
	}

	current.handleCallback(t.Context(), bot.Callback{
		ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: buttons[approveButton],
	})

	for len(current.desks.approved) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the wait for the mode never ended")
		}
	}

	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasSuffix(call.text(), "\n\nApproved.")
	})

	if !slices.Equal(approved, []string{planRequest}) || len(revised) != 0 || len(released) != 0 {
		t.Fatalf("approved = %v, revised = %v, released = %v", approved, revised, released)
	}
}

type deskDialogRig struct {
	current  *loop
	fake     *fakeTelegram
	port     *fakeHandOver
	answered []string
	approved []string
	revised  []string
	released []string
}

func newDeskDialogRig(t *testing.T) *deskDialogRig {
	t.Helper()

	rig := &deskDialogRig{
		current: nil,
		fake: &fakeTelegram{
			server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
		},
		port:     &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil},
		answered: nil, approved: nil, revised: nil, released: nil,
	}
	rig.fake.server = httptest.NewServer(rig.fake)

	t.Cleanup(rig.fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	rig.current = newLoop(Options{
		Bot: bot.New(rig.fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: rig.port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			rig.released = append(rig.released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			rig.answered = append(rig.answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			rig.approved = append(rig.approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			rig.revised = append(rig.revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
		},
	})

	rig.current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { rig.current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	return rig
}

func (r *deskDialogRig) openDesk(t *testing.T) {
	t.Helper()

	r.current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(r.current.desks.starts) > 0 {
		select {
		case call := <-r.current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}
}

func (r *deskDialogRig) event(kind attached.EventKind, requestID, text string) attached.Event {
	return attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: requestID, WorkFolder: "", InputKey: "",
		Kind: kind, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: text,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	}
}

func (r *deskDialogRig) askPlan(t *testing.T) map[string]string {
	t.Helper()

	r.current.handleDeskEvent(t.Context(), r.event(attached.EventPlan, planRequest, planBody))

	sent := r.fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), planBody)
	})

	return buttonsOf(sent)
}

func (r *deskDialogRig) askQuestion(t *testing.T) map[string]string {
	t.Helper()

	asked := r.event(attached.EventQuestion, questionRequest, "")
	asked.Questions = []owned.Question{{
		Header: flavorHeader, Text: flavorText, Multi: false,
		Options: []owned.Option{
			{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
		},
	}}

	r.current.handleDeskEvent(t.Context(), asked)

	sent := r.fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), flavorText)
	})

	return buttonsOf(sent)
}

func (r *deskDialogRig) tap(data string) {
	r.current.handleCallback(context.Background(), bot.Callback{
		ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: data,
	})
}

func buttonsOf(sent telegramCall) map[string]string {
	buttons := map[string]string{}
	markup, _ := sent.params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)

	for _, row := range rows {
		cells, _ := row.([]any)

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			label, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			buttons[label] = data
		}
	}

	return buttons
}

func TestDeskKeepPlanningGivesTheStopFlagAndEndsTheTurnSoThatTheNextTextIsAPrompt(t *testing.T) {
	t.Parallel()

	rig := newDeskDialogRig(t)
	rig.openDesk(t)

	buttons := rig.askPlan(t)

	rig.tap(buttons[keepButton])

	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasSuffix(call.text(), keptOutcome) && strings.Contains(call.text(), planBody)
	})
	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Stopped")
	})

	rig.current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: typedChange, Caption: "",
		AlbumID: "", Attachments: nil,
	})
	rig.current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, "marker")
	rig.fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "marker")
	})

	queued := false

	for _, call := range rig.fake.all(methodSendMessage) {
		queued = queued || strings.Contains(call.text(), deskQueuedText)
	}

	offers := rig.port.taken()

	if !slices.Equal(rig.revised, []string{"pl1:" + keepMessage + ":true"}) || queued ||
		len(offers) != 1 || offers[0].text != typedChange || len(rig.released) != 0 ||
		len(rig.current.plans) != 0 {
		t.Fatalf("revised = %v, queued = %v, offers = %v", rig.revised, queued, offers)
	}
}

func TestDeskTypedChangeGivesTheFramedRefusalToTheDriverAndKeepsTheTurn(t *testing.T) {
	t.Parallel()

	rig := newDeskDialogRig(t)
	rig.openDesk(t)
	rig.askPlan(t)

	rig.current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: typedChange, Caption: "",
		AlbumID: "", Attachments: nil,
	})

	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasSuffix(call.text(), notApproved) && strings.Contains(call.text(), planBody)
	})
	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingProgress)
	})

	wantRevised := []string{"pl1:" + typedChange + ":false"}

	if !slices.Equal(rig.revised, wantRevised) || len(rig.approved) != 0 ||
		len(rig.released) != 0 || len(rig.current.plans) != 0 || len(rig.port.taken()) != 0 {
		t.Fatalf("revised = %v, approved = %v, offers = %v", rig.revised, rig.approved, rig.port.taken())
	}
}

func TestDeskTopicDeletionDiscardsAnOpenQuestionAndPlanAndReleasesThem(t *testing.T) {
	t.Parallel()

	rig := newDeskDialogRig(t)
	rig.openDesk(t)

	questionButtons := rig.askQuestion(t)
	planButtons := rig.askPlan(t)

	rig.current.dropTopic(topicKey{chatID: deskChat, threadID: deskThread})

	rig.tap(questionButtons[sweetOption])
	rig.fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
		return call.text() == questionClosed
	})
	rig.tap(planButtons[approveButton])
	rig.fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
		return call.text() == planClosed
	})

	changed := false

	for _, call := range rig.fake.all(updateMethod) {
		changed = changed || strings.Contains(call.text(), planBody) ||
			strings.Contains(call.text(), "Claude asked")
	}

	released := slices.Clone(rig.released)
	slices.Sort(released)

	if !slices.Equal(released, []string{planRequest, questionRequest}) || changed ||
		len(rig.current.questions) != 0 || len(rig.current.plans) != 0 ||
		len(rig.answered) != 0 || len(rig.approved) != 0 {
		t.Fatalf("released = %v, changed = %v, answered = %v, approved = %v",
			released, changed, rig.answered, rig.approved)
	}
}

func TestDeskPlanApprovedFromTheTurnEndShowsNoModeAndKeepsNothingOpen(t *testing.T) {
	t.Parallel()

	rig := newDeskDialogRig(t)
	rig.openDesk(t)

	buttons := rig.askPlan(t)

	rig.tap(buttons[approveButton])
	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingProgress)
	})

	rig.current.handleDeskEvent(t.Context(), rig.event(attached.EventAnswer, "", "Done."))

	rig.fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return strings.HasSuffix(call.text(), "\n\nApproved.") && strings.Contains(call.text(), planBody)
	})

	if !slices.Equal(rig.approved, []string{planRequest}) || len(rig.current.plans) != 0 ||
		len(rig.current.desks.approved) != 0 || len(rig.released) != 0 {
		t.Fatalf("approved = %v, released = %v", rig.approved, rig.released)
	}
}

func TestDeskTextAnswersAnOpenQuestionAndOtherwiseIsAPrompt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	var (
		answered []string
		approved []string
		revised  []string
		released []string
	)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			answered = append(answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			approved = append(approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: []owned.Question{{
			Header: flavorHeader, Text: flavorText, Multi: false,
			Options: []owned.Option{
				{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
			},
		}}, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventQuestion, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolQuestion, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Claude asks")
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "My own answer", Caption: "",
		AlbumID: "", Attachments: nil,
	})
	fake.waitFor(t, updateMethod, func(call telegramCall) bool {
		return call.text() == "Claude asked\n\nFlavor: My own answer"
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: "Next prompt", Caption: "",
		AlbumID: "", Attachments: nil,
	})

	offers := port.taken()

	if !slices.Equal(answered, []string{"q1[[My own answer]]"}) || len(offers) != 1 ||
		offers[0].text != "Next prompt" || len(released) != 0 {
		t.Fatalf("answered = %v, offers = %+v", answered, offers)
	}
}

func TestDeskQuestionEndsAtTheDeskWithAnAnswerOrNone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		end          attached.Event
		wantNote     string
		wantReleased []string
		wantClosed   string
	}{
		{
			name: "question answered at the desk",
			end: attached.Event{
				Questions: nil, Finished: &attached.Finished{
					Kind: attached.FinishedQuestion, Answers: map[string]string{
						flavorText: sourOption, toppingText: seedsOption,
					}, Mode: "",
				},
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "Q:a",
				Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote:     "Claude asked\n\nFlavor: Sour\nToppings: Seeds\n\nAnswered at the desk.",
			wantReleased: []string{questionRequest}, wantClosed: questionClosed,
		},
		{
			name: "question closed at the desk",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventRequestGone, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote: "Closed at the desk with no answer.", wantReleased: nil,
			wantClosed: questionClosed,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}

			var (
				answered []string
				approved []string
				revised  []string
				released []string
			)

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
				OwnerMessages: nil,
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
				},
				DeskAnswer: func(id string, answers [][]string) error {
					answered = append(answered, fmt.Sprint(id, answers))

					return nil
				},
				DeskApprove: func(id string) error {
					approved = append(approved, id)

					return nil
				},
				DeskRevise: func(id, text string, stop bool) error {
					revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

					return nil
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: []owned.Question{
					{
						Header: flavorHeader, Text: flavorText, Multi: false,
						Options: []owned.Option{
							{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
						},
					},
					{
						Header: toppingHeader, Text: toppingText, Multi: true,
						Options: []owned.Option{
							{Label: nutsOption, Description: ""}, {Label: seedsOption, Description: ""},
						},
					},
				}, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventQuestion, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), "Claude asks")
			})

			buttons := map[string]string{}
			markup, _ := sent.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			for _, row := range rows {
				cells, _ := row.([]any)

				for _, cell := range cells {
					button, _ := cell.(map[string]any)
					label, _ := button["text"].(string)
					data, _ := button["callback_data"].(string)
					buttons[label] = data
				}
			}

			current.handleDeskEvent(t.Context(), test.end)

			fake.waitFor(t, updateMethod, func(call telegramCall) bool {
				return strings.HasSuffix(call.text(), test.wantNote)
			})

			for _, data := range buttons {
				current.handleCallback(t.Context(), bot.Callback{
					ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: data,
				})
			}

			fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
				return call.text() == test.wantClosed
			})

			open := len(answered) + len(approved) + len(revised) + len(current.questions) +
				len(current.plans) + len(current.desks.requests)

			if !slices.Equal(released, test.wantReleased) || open != 0 {
				t.Fatalf("released = %v, answered = %v, approved = %v", released, answered, approved)
			}
		})
	}
}

func TestDeskQuestionEndsWithTheTurnTheTimeOrTgc(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		end          attached.Event
		stop         bool
		wantNote     string
		wantReleased []string
		wantClosed   string
	}{
		{
			name: "question open when the turn ends",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "done",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			stop: false, wantNote: "Closed at the desk with no answer.",
			wantReleased: []string{questionRequest}, wantClosed: questionClosed,
		},
		{
			name: "question not answered in time",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventRequestExpired, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			stop: false, wantNote: "Not answered here in time. Answer at the desk.",
			wantReleased: nil, wantClosed: questionClosed,
		},
		{
			name: "question open when tgc stops",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventNone, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			stop: true, wantNote: "Not answered: tgc stopped.",
			wantReleased: []string{questionRequest}, wantClosed: questionClosed,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}

			var (
				answered []string
				approved []string
				revised  []string
				released []string
			)

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
				OwnerMessages: nil,
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
				},
				DeskAnswer: func(id string, answers [][]string) error {
					answered = append(answered, fmt.Sprint(id, answers))

					return nil
				},
				DeskApprove: func(id string) error {
					approved = append(approved, id)

					return nil
				},
				DeskRevise: func(id, text string, stop bool) error {
					revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

					return nil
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: []owned.Question{
					{
						Header: flavorHeader, Text: flavorText, Multi: false,
						Options: []owned.Option{
							{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
						},
					},
					{
						Header: toppingHeader, Text: toppingText, Multi: true,
						Options: []owned.Option{
							{Label: nutsOption, Description: ""}, {Label: seedsOption, Description: ""},
						},
					},
				}, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventQuestion, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), "Claude asks")
			})

			buttons := map[string]string{}
			markup, _ := sent.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			for _, row := range rows {
				cells, _ := row.([]any)

				for _, cell := range cells {
					button, _ := cell.(map[string]any)
					label, _ := button["text"].(string)
					data, _ := button["callback_data"].(string)
					buttons[label] = data
				}
			}

			if test.stop {
				current.releaseDesks()
			} else {
				current.handleDeskEvent(t.Context(), test.end)
			}

			fake.waitFor(t, updateMethod, func(call telegramCall) bool {
				return strings.HasSuffix(call.text(), test.wantNote)
			})

			for _, data := range buttons {
				current.handleCallback(t.Context(), bot.Callback{
					ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: data,
				})
			}

			fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
				return call.text() == test.wantClosed
			})

			open := len(answered) + len(approved) + len(revised) + len(current.questions) +
				len(current.plans) + len(current.desks.requests)

			if !slices.Equal(released, test.wantReleased) || open != 0 {
				t.Fatalf("released = %v, answered = %v, approved = %v", released, answered, approved)
			}
		})
	}
}

func TestDeskPlanEndsAtTheDeskWithAnApprovalOrARefusal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		end          attached.Event
		wantNote     string
		wantReleased []string
		wantClosed   string
	}{
		{
			name: "plan approved at the desk",
			end: attached.Event{
				Questions: nil,
				Finished:  &attached.Finished{Kind: attached.FinishedPlan, Answers: nil, Mode: autoMode},
				Busy:      false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "P:a",
				Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolPlan, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote:     "Approved at the desk. Mode: " + autoMode + ".",
			wantReleased: []string{planRequest}, wantClosed: planClosed,
		},
		{
			name: "plan refused at the desk",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventRequestGone, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolPlan, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote: "Not approved at the desk.", wantReleased: nil,
			wantClosed: planClosed,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}

			var (
				answered []string
				approved []string
				revised  []string
				released []string
			)

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
				OwnerMessages: nil,
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
				},
				DeskAnswer: func(id string, answers [][]string) error {
					answered = append(answered, fmt.Sprint(id, answers))

					return nil
				},
				DeskApprove: func(id string) error {
					approved = append(approved, id)

					return nil
				},
				DeskRevise: func(id, text string, stop bool) error {
					revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

					return nil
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventPlan, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: planBody,
				Step:   attached.Step{Tool: toolPlan, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), planBody)
			})

			buttons := map[string]string{}
			markup, _ := sent.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			for _, row := range rows {
				cells, _ := row.([]any)

				for _, cell := range cells {
					button, _ := cell.(map[string]any)
					label, _ := button["text"].(string)
					data, _ := button["callback_data"].(string)
					buttons[label] = data
				}
			}

			current.handleDeskEvent(t.Context(), test.end)

			fake.waitFor(t, updateMethod, func(call telegramCall) bool {
				return strings.HasSuffix(call.text(), test.wantNote)
			})

			for _, data := range buttons {
				current.handleCallback(t.Context(), bot.Callback{
					ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: data,
				})
			}

			fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
				return call.text() == test.wantClosed
			})

			open := len(answered) + len(approved) + len(revised) + len(current.questions) +
				len(current.plans) + len(current.desks.requests)

			if !slices.Equal(released, test.wantReleased) || open != 0 {
				t.Fatalf("released = %v, answered = %v, approved = %v", released, answered, approved)
			}
		})
	}
}

func TestDeskPlanEndsWithTheNextPromptOrTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		end          attached.Event
		wantNote     string
		wantReleased []string
		wantClosed   string
	}{
		{
			name: "plan open when the next prompt comes",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "next",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote:     "Not approved at the desk.",
			wantReleased: []string{planRequest}, wantClosed: planClosed,
		},
		{
			name: "plan open when the session ends",
			end: attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			},
			wantNote:     "Not answered: the session ended.",
			wantReleased: []string{planRequest}, wantClosed: planClosed,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}

			var (
				answered []string
				approved []string
				revised  []string
				released []string
			)

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
				OwnerMessages: nil,
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
				},
				DeskAnswer: func(id string, answers [][]string) error {
					answered = append(answered, fmt.Sprint(id, answers))

					return nil
				},
				DeskApprove: func(id string) error {
					approved = append(approved, id)

					return nil
				},
				DeskRevise: func(id, text string, stop bool) error {
					revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

					return nil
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: "", Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Finished: nil,
				Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
				Kind: attached.EventPlan, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: planBody,
				Step:   attached.Step{Tool: toolPlan, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), planBody)
			})

			buttons := map[string]string{}
			markup, _ := sent.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			for _, row := range rows {
				cells, _ := row.([]any)

				for _, cell := range cells {
					button, _ := cell.(map[string]any)
					label, _ := button["text"].(string)
					data, _ := button["callback_data"].(string)
					buttons[label] = data
				}
			}

			current.handleDeskEvent(t.Context(), test.end)

			fake.waitFor(t, updateMethod, func(call telegramCall) bool {
				return strings.HasSuffix(call.text(), test.wantNote)
			})

			for _, data := range buttons {
				current.handleCallback(t.Context(), bot.Callback{
					ID: tapFirst, ChatID: deskChat, ThreadID: deskThread, Data: data,
				})
			}

			fake.waitFor(t, callbackMethod, func(call telegramCall) bool {
				return call.text() == test.wantClosed
			})

			open := len(answered) + len(approved) + len(revised) + len(current.questions) +
				len(current.plans) + len(current.desks.requests)

			if !slices.Equal(released, test.wantReleased) || open != 0 {
				t.Fatalf("released = %v, answered = %v, approved = %v", released, answered, approved)
			}
		})
	}
}

func TestDeskQuestionOfASessionWithNoTopicIsReleasedAndShowsNothing(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	var (
		answered []string
		approved []string
		revised  []string
		released []string
	)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil, FileRequests: nil,
		OwnerMessages: nil,
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
		},
		DeskAnswer: func(id string, answers [][]string) error {
			answered = append(answered, fmt.Sprint(id, answers))

			return nil
		},
		DeskApprove: func(id string) error {
			approved = append(approved, id)

			return nil
		},
		DeskRevise: func(id, text string, stop bool) error {
			revised = append(revised, fmt.Sprint(id, ":", text, ":", stop))

			return nil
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	delete(current.desks.sessions, deskKey)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: []owned.Question{
			{
				Header: flavorHeader, Text: flavorText, Multi: false,
				Options: []owned.Option{
					{Label: sweetOption, Description: mildText}, {Label: sourOption, Description: sharpText},
				},
			},
			{
				Header: toppingHeader, Text: toppingText, Multi: true,
				Options: []owned.Option{
					{Label: nutsOption, Description: ""}, {Label: seedsOption, Description: ""},
				},
			},
		}, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: questionRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventQuestion, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolQuestion, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Finished: nil,
		Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "", InputKey: "",
		Kind: attached.EventPlan, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: planBody,
		Step:   attached.Step{Tool: toolPlan, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if !slices.Equal(released, []string{questionRequest, planRequest}) ||
		len(current.questions) != 0 || len(current.plans) != 0 {
		t.Fatalf("released = %v", released)
	}
}
