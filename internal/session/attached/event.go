package attached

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
)

type Step struct {
	Tool   string
	Detail string
}

type Event struct {
	Kind            EventKind
	Key             string
	SessionID       string
	Folder          string
	Name            string
	ProcessID       int
	Text            string
	Step            Step
	Busy            bool
	PlaceholderName string
}
