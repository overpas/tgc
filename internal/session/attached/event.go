package attached

import "github.com/overpas/tgc/internal/session/owned"

type EventKind int

const (
	EventNone EventKind = iota
	EventPrompt
	EventStep
	EventNote
	EventWaiting
	EventAnswer
	EventEnd
	EventListed
	EventFinished
	EventPermission
	EventRequestGone
	EventRequestExpired
	EventQuestion
	EventPlan
	EventSubagentStep
)

type Step struct {
	Tool   string
	Detail string
}

type Notice struct {
	Line   string
	Detail string
}

type DeskAnswerKind int

const (
	DeskAnswerQuestion DeskAnswerKind = iota
	DeskAnswerPlan
)

type DeskAnswer struct {
	Kind    DeskAnswerKind
	Answers map[string]string
	Mode    string
}

type Event struct {
	Kind            EventKind
	Key             string
	SessionID       string
	Folder          string
	WorkFolder      string
	Name            string
	ProcessID       int
	Text            string
	Step            Step
	Busy            bool
	PlaceholderName string
	RequestID       string
	InputKey        string
	Notice          Notice
	Questions       []owned.Question
	DeskAnswer      *DeskAnswer
}
