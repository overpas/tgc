package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	onlyTextAssistantText = "Only text reaches the assistant."
	assistantStartText    = "Cannot start the assistant: "
	assistantReachText    = "Cannot reach the assistant: "
	assistantEndedText    = "The assistant stopped. Your next message starts it again " +
		"with an empty conversation."
	assistantRefusal    = "The assistant has only the tools of tgc."
	assistantNoTextNote = "The assistant sent no text."
)

type assistantSession interface {
	sessionSettings
	ProcessID() int
	Events() <-chan owned.Event
	Send(text string) error
	Stop()
	Refuse(requestID, message string) error
	AnswerTool(requestID, text string, failed bool) error
}

type startedAssistant struct {
	session assistantSession
	err     error
}

type assistantState struct {
	session assistantSession
	busy    bool
	queue   []queuedPrompt
}

func newAssistantState() assistantState {
	return assistantState{session: nil, busy: false, queue: nil}
}

func startOwnedAssistant(
	ctx context.Context, folder, sessionID string, spec owned.AssistantSpec,
) startedAssistant {
	started, err := owned.StartAssistant(ctx, folder, sessionID, spec)
	if err != nil {
		return startedAssistant{session: nil, err: err}
	}

	return startedAssistant{session: started, err: nil}
}

func (l *loop) handleMainMessage(
	ctx context.Context, message bot.Message, command string, isCommand bool,
) {
	reply := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case isCommand && command == commandModel:
		l.showAssistantModels(ctx, commandArgs(message.Text))
	case isCommand && isTopicCommand(command):
		l.sendNotice(reply, onlyTopicText(command))
	case isCommand:
		l.sendNotice(reply, helpText)
	case message.Text == "" || len(message.Attachments) > 0:
		l.sendNotice(reply, onlyTextAssistantText)
	default:
		l.tellAssistant(ctx, message.ID, message.Text)
	}
}

func (l *loop) showAssistantModels(ctx context.Context, args string) {
	if !l.ensureAssistant(ctx) {
		return
	}

	l.showPicker(l.mainTopic(), l.assistant.session, owned.SettingModel, args)
}

func (l *loop) ensureAssistant(ctx context.Context) bool {
	if l.assistant.session != nil {
		return true
	}

	sessionID, err := owned.NewID()
	if err != nil {
		l.sendNotice(l.mainTopic(), assistantStartText+err.Error())

		return false
	}

	started := l.startAssistant(ctx, l.options.AssistantFolder, sessionID, assistantSpec())
	if started.err != nil {
		if ctx.Err() == nil {
			l.sendNotice(l.mainTopic(), assistantStartText+started.err.Error())
		}

		return false
	}

	l.assistant.session = started.session

	l.forwarders.Go(func() { l.forwardAssistant(ctx, started.session) })

	return true
}

func (l *loop) forwardAssistant(ctx context.Context, session assistantSession) {
	for event := range session.Events() {
		l.post(func() { l.handleAssistantEvent(ctx, session, event) })
	}
}

func (l *loop) tellAssistant(ctx context.Context, messageID int64, text string) {
	if !l.ensureAssistant(ctx) {
		return
	}

	if l.assistant.busy {
		l.assistant.queue = append(
			l.assistant.queue, queuedPrompt{prompt: plainPrompt(text), messageID: messageID},
		)

		l.markWaitingMessage(l.mainTopic(), messageID)

		return
	}

	l.deliverToAssistant(text)
}

func (l *loop) deliverToAssistant(text string) {
	err := l.assistant.session.Send(text)
	if err != nil {
		l.sendNotice(l.mainTopic(), assistantReachText+err.Error())

		return
	}

	l.assistant.busy = true
}

func (l *loop) deliverWaiting() {
	for !l.assistant.busy && len(l.assistant.queue) > 0 {
		next := l.assistant.queue[0]
		l.assistant.queue = l.assistant.queue[1:]

		l.unmarkWaitingMessage(l.mainTopic(), next.messageID)
		l.deliverToAssistant(next.prompt.text)
	}
}

func (l *loop) handleAssistantEvent(
	ctx context.Context, session assistantSession, event owned.Event,
) {
	if l.assistant.session != session {
		return
	}

	switch event.Kind {
	case owned.EventResult:
		l.finishAssistantTurn(event)
	case owned.EventToolCall:
		result := l.runTool(ctx, event.Request.Tool, event.Arguments)

		err := session.AnswerTool(event.Request.ID, result.text, result.failed)
		if err != nil {
			l.reportf("Cannot answer the assistant: %v", err)
		}
	case owned.EventPermission, owned.EventQuestion, owned.EventPlan:
		err := session.Refuse(event.Request.ID, assistantRefusal)
		if err != nil {
			l.reportf("Cannot refuse the assistant: %v", err)
		}
	case owned.EventEnded:
		l.loseAssistant()
	case owned.EventStep, owned.EventText, owned.EventCancel, owned.EventTitle, owned.EventCleared:
	}
}

func (l *loop) finishAssistantTurn(result owned.Event) {
	l.assistant.busy = false

	if result.Failed {
		l.sendNotice(l.mainTopic(), "Error: "+result.Text)
	} else {
		l.sendMarkdownOr(l.mainTopic(), result.Text, assistantNoTextNote)
	}

	l.deliverWaiting()
}

func (l *loop) loseAssistant() {
	session := l.assistant.session

	l.markStopped(session.ProcessID())
	session.Stop()

	dropped := l.dropAssistantQueue()
	l.assistant = newAssistantState()

	l.dropPickers(session)

	l.sendNotice(l.mainTopic(), assistantEndedText+droppedText(dropped))
}

func (l *loop) dropAssistantQueue() int {
	for _, queued := range l.assistant.queue {
		l.unmarkWaitingMessage(l.mainTopic(), queued.messageID)
	}

	dropped := len(l.assistant.queue)
	l.assistant.queue = nil

	return dropped
}
