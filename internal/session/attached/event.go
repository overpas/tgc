package attached

type EventKind int

const (
	EventPrompt EventKind = iota
	EventStep
	EventNote
	EventWaiting
	EventAnswer
	EventEnd
)

type Step struct {
	Tool   string
	Detail string
}

type Event struct {
	Kind      EventKind
	Key       string
	SessionID string
	Folder    string
	Name      string
	ProcessID int
	Text      string
	Step      Step
}
