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
	EventCompaction
	EventQuestion
	EventPlan
	EventClearEnd
)

type Step struct {
	Tool   string
	Detail string
}

type Notice struct {
	Line   string
	Detail string
}

type DialogKind int

const (
	DialogQuestion DialogKind = iota
	DialogPlan
)

type DialogResult struct {
	Kind      DialogKind
	Answers   map[string]string
	ModeLabel string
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
	Dialog          *DialogResult
	SettingLabels   owned.SettingLabels
}
