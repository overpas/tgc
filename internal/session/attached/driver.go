package attached

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/wire"
)

const (
	hookPrompt       = "UserPromptSubmit"
	hookToolUse      = "PreToolUse"
	hookDisplay      = "MessageDisplay"
	hookStop         = "Stop"
	hookEnd          = "SessionEnd"
	hookNotify       = "Notification"
	hookPermission   = "PermissionRequest"
	hookToolFinished = "PostToolUse"
	hookCompact      = "PreCompact"
	toolQuestion     = "AskUserQuestion"
	toolPlan         = "ExitPlanMode"
	permissionKind   = "permission_prompt"
	endedByClear     = "clear"
	maxOpenNotes     = 64
	maxAttachments   = 256
)

type envelope struct {
	PID     int             `json:"pid"`
	Payload json.RawMessage `json:"payload"`
}

func dropped() (Event, bool) {
	var none Event

	return none, false
}

func Wrap(pid int, payload []byte) ([]byte, error) {
	data, err := json.Marshal(envelope{PID: pid, Payload: payload})
	if err != nil {
		return nil, fmt.Errorf("wrap the hook payload: %w", err)
	}

	return data, nil
}

type Driver struct {
	home        string
	lookup      processLookup
	mutex       sync.Mutex
	notes       map[string]*strings.Builder
	attachments map[int]attachment
	prompts     *promptQueues
	requests    *waitingRequests
	labels      map[string]labelsEntry
	moved       map[string]movedLane
	desktop     *desktopCache
	turns       *turnsCache
}

func New(home string) *Driver {
	driver := &Driver{
		home: home, lookup: owned.ProcessOf, mutex: sync.Mutex{},
		notes: map[string]*strings.Builder{}, attachments: map[int]attachment{},
		prompts: nil, requests: newWaitingRequests(), labels: map[string]labelsEntry{},
		moved:   map[string]movedLane{},
		desktop: newDesktopCache(), turns: newTurnsCache(),
	}

	driver.prompts = newPromptQueues(defaultTiming(), driver.sessionRunning)

	return driver
}

func (d *Driver) Alive(ctx context.Context, pid int, key string) bool {
	found, ok := d.read(pid)

	return ok && found.key() == key && running(found, pid, d.reading(ctx, pid))
}

func unwrap(data []byte) (envelope, wire.Node, bool) {
	var wrapped envelope

	err := json.Unmarshal(data, &wrapped)
	if err != nil {
		return wrapped, wire.Node{}, false
	}

	payload, err := wire.Parse(wrapped.Payload)
	if err != nil {
		return wrapped, payload, false
	}

	return wrapped, payload, true
}

func Discardable(data []byte) bool {
	_, payload, ok := unwrap(data)

	return ok && payload.Key("hook_event_name").Text() == hookDisplay && !payload.Key("final").Bool()
}

func handledEvents() []string {
	return append(neededEvents(), hookToolFinished, hookCompact)
}

func (d *Driver) Handle(ctx context.Context, data []byte) (Event, bool) {
	wrapped, payload, valid := unwrap(data)
	if !valid {
		return dropped()
	}

	name := payload.Key("hook_event_name").Text()
	if !slices.Contains(handledEvents(), name) {
		return dropped()
	}

	base, found, ok := d.deskEvent(ctx, wrapped.PID, payload)
	if !ok {
		return dropped()
	}

	event, accepted := d.translate(name, payload, found, base)
	if !accepted {
		return dropped()
	}

	return event, true
}

func (d *Driver) deskEvent(
	ctx context.Context, hookPID int, payload wire.Node,
) (Event, record, bool) {
	var (
		none      Event
		noRecord  record
		sessionID = payload.Key("session_id").Text()
		cwd       = payload.Key("cwd").Text()
	)

	if sessionID == "" || cwd == "" {
		return none, noRecord, false
	}

	found, link, ok := d.attachmentOf(ctx, hookPID)
	if !ok || !link.desk {
		return none, noRecord, false
	}

	folder := projectOf(cwd)
	if owned.IsTemporary(folder) {
		return none, noRecord, false
	}

	return Event{
		Kind: EventNone, Key: found.key(), SessionID: sessionID, Folder: folder,
		WorkFolder: d.checkedFolder(cwd, sessionID), Name: found.title(), ProcessID: link.pid, Text: "",
		Step: Step{Tool: "", Detail: ""}, Busy: false,
		PlaceholderName: found.placeholderName(), RequestID: "", InputKey: "",
		Notice: Notice{Line: "", Detail: ""}, Questions: nil, Dialog: nil,
		SettingLabels: d.labelsAfter(found.key(), found.Cwd, sessionID, payload),
	}, found, true
}

func (d *Driver) translate(
	name string, payload wire.Node, found record, base Event,
) (Event, bool) {
	switch name {
	case hookPrompt:
		base.Kind = EventPrompt
		prompt := payload.Key("prompt").Text()
		base.Text, base.Notice = readPrompt(prompt)

		return base, strings.TrimSpace(prompt) != ""
	case hookToolUse:
		tool := payload.Key("tool_name").Text()
		if staysAtDesk(tool) {
			base.Kind = EventWaiting

			return base, true
		}

		base.Kind = EventStep
		base.Step = toolStep(payload)

		return base, tool != ""
	case hookToolFinished:
		base.Kind = EventFinished
		base.InputKey = inputKey(payload)
		base.Dialog = dialogResult(payload)

		return base, payload.Key("tool_name").Text() != ""
	case hookCompact:
		return compactionEvent(base), true
	case hookPermission:
		base.Kind = EventWaiting

		return base, true
	case hookNotify:
		base.Kind = EventWaiting

		return base, payload.Key("notification_type").Text() == permissionKind
	case hookDisplay:
		return d.assemble(payload, base)
	case hookStop:
		base.Kind = EventAnswer
		base.Text = payload.Key("last_assistant_message").Text()

		return base, true
	case hookEnd:
		return d.endEvent(payload, found, base)
	}

	return dropped()
}

func (d *Driver) endEvent(payload wire.Node, found record, base Event) (Event, bool) {
	d.forgetNotes(base.Key)

	base.Kind = EventEnd

	if payload.Key("reason").Text() == endedByClear {
		if found.HostSessionID != "" {
			return base, false
		}

		base.Kind = EventClearEnd
	}

	d.forgetLabels(base.Key)

	return base, true
}

func staysAtDesk(tool string) bool {
	return tool == toolQuestion || tool == toolPlan
}

func dialogResult(payload wire.Node) *DialogResult {
	switch payload.Key("tool_name").Text() {
	case toolQuestion:
		given, _ := payload.Path("tool_input", "answers").Raw().(map[string]any)
		if len(given) == 0 {
			return nil
		}

		answers := make(map[string]string, len(given))

		for question, answer := range given {
			text, _ := answer.(string)
			answers[question] = text
		}

		return &DialogResult{Kind: DialogQuestion, Answers: answers, ModeLabel: ""}
	case toolPlan:
		mode := owned.ModeLabel(payload.Key("permission_mode").Text())

		return &DialogResult{Kind: DialogPlan, Answers: nil, ModeLabel: mode}
	}

	return nil
}

func compactionEvent(base Event) Event {
	compaction := owned.CompactionStep()
	base.Kind = EventCompaction
	base.Step = Step{Tool: compaction.Tool, Detail: compaction.Detail}

	return base
}

func toolStep(payload wire.Node) Step {
	return Step{
		Tool:   payload.Key("tool_name").Text(),
		Detail: owned.StepDetail(payload.Key("cwd").Text(), payload.Key("tool_input")),
	}
}

func inputKey(payload wire.Node) string {
	data, err := json.Marshal(payload.Key("tool_input").Raw())
	if err != nil {
		return ""
	}

	sum := sha256.Sum256(data)

	return payload.Key("tool_name").Text() + ":" + hex.EncodeToString(sum[:])
}

func (d *Driver) assemble(payload wire.Node, base Event) (Event, bool) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	noteID := base.Key + "/" + payload.Key("message_id").Text()

	if len(d.notes) >= maxOpenNotes {
		clear(d.notes)
	}

	text, open := d.notes[noteID]
	if !open {
		text = new(strings.Builder)
		d.notes[noteID] = text
	}

	text.WriteString(payload.Key("delta").Text())

	if !payload.Key("final").Bool() {
		return dropped()
	}

	delete(d.notes, noteID)

	base.Kind = EventNote
	base.Text = text.String()

	return base, strings.TrimSpace(base.Text) != ""
}

func (d *Driver) forgetNotes(key string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	for noteID := range d.notes {
		if strings.HasPrefix(noteID, key+"/") {
			delete(d.notes, noteID)
		}
	}
}
