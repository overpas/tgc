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
	EventFinished
	EventRequest
	EventRequestGone
	EventRequestExpired
	EventCompaction
)

type Step struct {
	Tool   string
	Detail string
}

type Notice struct {
	Line   string
	Detail string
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
}
