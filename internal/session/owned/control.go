package owned

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	startWait   = 30 * time.Second
	controlWait = 10 * time.Second
	startID     = "req_init"
	typeControl = "control_request"
	behaviorKey = "behavior"
	fullPrefix  = "claude-"
	modeDefault = "default"
	modePlan    = "plan"
	keySubtype  = "subtype"
	keyRequest  = "request"
	keyModel    = "model"
	keyResponse = "response"
	keyRequestI = "request_id"
	subtypeErr  = "error"
	noEffort    = "default"
	descCut     = " · "
)

type Setting int

const (
	SettingMode Setting = iota
	SettingModel
	SettingEffort
)

type Choice struct {
	Key     string
	Label   string
	Line    string
	Current bool
}

type Options struct {
	Current string
	Model   string
	Choices []Choice
}

type refusal string

func (r refusal) Error() string {
	return string(r)
}

var (
	errNoAnswer     = errors.New("the session did not answer in time")
	errSessionEnded = errors.New("the session ended")
	errUnknownKey   = errors.New("this choice is not known")
)

type reply struct {
	failure string
	body    wire.Node
}

type modelEntry struct {
	value       string
	resolved    string
	display     string
	description string
	levels      []string
	effort      bool
}

type catalog struct {
	models   []modelEntry
	mode     string
	prePlan  string
	modelKey string
	effort   string
}

type modeEntry struct {
	key         string
	label       string
	description string
}

func modeList() []modeEntry {
	return []modeEntry{
		{key: modeDefault, label: "Default", description: "asks before edits and commands"},
		{key: "acceptEdits", label: "Accept edits", description: "edits files with no question"},
		{key: modePlan, label: "Plan", description: "plans first and asks for approval"},
		{key: "auto", label: "Auto", description: "decides by itself"},
	}
}

func extraMode(mode string) (string, bool) {
	switch mode {
	case "dontAsk":
		return "Don't ask", true
	case "bypassPermissions":
		return "Bypass permissions", true
	}

	return "", false
}

func (s *Session) awaitStart() error {
	var answer reply

	select {
	case answer = <-s.start:
	case <-time.After(startWait):
		return errNoAnswer
	case <-s.done:
		return errSessionEnded
	}

	if answer.failure != "" {
		return refusal(answer.failure)
	}

	models := make([]modelEntry, 0)

	for _, item := range answer.body.Key("models").List() {
		levels := make([]string, 0)
		for _, level := range item.Key("supportedEffortLevels").List() {
			levels = append(levels, level.Text())
		}

		models = append(models, modelEntry{
			value:       item.Key("value").Text(),
			resolved:    item.Key("resolvedModel").Text(),
			display:     item.Key("displayName").Text(),
			description: item.Key("description").Text(),
			levels:      levels,
			effort:      item.Key("supportsEffort").Bool(),
		})
	}

	s.mutex.Lock()
	s.catalog.models = models
	s.catalog.mode = answer.body.Key("current_permission_mode").Text()
	s.mutex.Unlock()

	_ = s.refreshSettings()

	return nil
}

func (s *Session) call(request map[string]any) (wire.Node, error) {
	answer := make(chan reply, 1)

	s.mutex.Lock()
	s.calls++
	callID := "req_" + strconv.Itoa(s.calls)
	s.replies[callID] = answer
	s.mutex.Unlock()

	err := s.write(map[string]any{typeKey: typeControl, keyRequestI: callID, keyRequest: request})
	if err != nil {
		s.forget(callID)

		return wire.Node{}, err
	}

	select {
	case received := <-answer:
		if received.failure != "" {
			return wire.Node{}, refusal(received.failure)
		}

		return received.body, nil
	case <-time.After(controlWait):
		s.forget(callID)

		return wire.Node{}, errNoAnswer
	case <-s.done:
		return wire.Node{}, errSessionEnded
	}
}

func (s *Session) forget(id string) {
	s.mutex.Lock()
	delete(s.replies, id)
	s.mutex.Unlock()
}

func (s *Session) handleControlResponse(node wire.Node) {
	response := node.Key(keyResponse)
	id := response.Key(keyRequestI).Text()

	s.mutex.Lock()
	answer, found := s.replies[id]
	delete(s.replies, id)
	s.mutex.Unlock()

	if !found {
		return
	}

	received := reply{failure: "", body: response.Key(keyResponse)}

	if response.Key(keySubtype).Text() == subtypeErr {
		received.failure = response.Key(subtypeErr).Text()
		if received.failure == "" {
			received.failure = "Claude Code refused the request."
		}
	}

	answer <- received
}

func (s *Session) refreshSettings() error {
	body, err := s.call(map[string]any{keySubtype: "get_settings"})
	if err != nil {
		return err
	}

	applied := body.Key("applied")

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.catalog.effort = applied.Key("effort").Text()

	if s.catalog.modelKey != "" {
		return nil
	}

	current := applied.Key(keyModel).Text()

	for _, entry := range s.catalog.models {
		if entry.value == current || (entry.resolved != "" && entry.resolved == current) {
			s.catalog.modelKey = entry.value

			return nil
		}
	}

	s.catalog.modelKey = current

	return nil
}

func (s *Session) Options(setting Setting) (Options, error) {
	switch setting {
	case SettingMode:
		return s.modeOptions(), nil
	case SettingModel:
		return s.modelOptions(), nil
	case SettingEffort:
		return s.effortOptions()
	}

	return Options{Current: "", Model: "", Choices: nil}, nil
}

func (s *Session) modeOptions() Options {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	choices := make([]Choice, 0, len(modeList()))

	for _, entry := range modeList() {
		choices = append(choices, Choice{
			Key: entry.key, Label: entry.label, Line: entry.label + ": " + entry.description,
			Current: entry.key == s.catalog.mode,
		})
	}

	return Options{Current: modeLabel(s.catalog.mode), Model: "", Choices: choices}
}

func (s *Session) modelOptions() Options {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	current, _ := s.currentEntry()
	choices := make([]Choice, 0)

	for _, entry := range s.catalog.models {
		if strings.HasPrefix(entry.value, fullPrefix) {
			continue
		}

		choices = append(choices, Choice{
			Key: entry.value, Label: buttonLabel(entry),
			Line:    entry.display + ": " + entry.description,
			Current: entry.value == current.value,
		})
	}

	return Options{Current: s.modelLabel(), Model: "", Choices: choices}
}

func (s *Session) effortOptions() (Options, error) {
	err := s.refreshSettings()
	if err != nil {
		return Options{Current: "", Model: "", Choices: nil}, err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	options := Options{Current: "", Model: s.modelLabel(), Choices: nil}

	entry, found := s.currentEntry()
	if !found || !entry.effort {
		return options, nil
	}

	options.Current = s.catalog.effort
	if options.Current == "" {
		options.Current = noEffort
	}

	for _, level := range entry.levels {
		options.Choices = append(options.Choices, Choice{
			Key: level, Label: level, Line: "", Current: level == s.catalog.effort,
		})
	}

	return options, nil
}

func (s *Session) Match(setting Setting, name string) (string, bool) {
	wanted := normalize(name)
	if wanted == "" {
		return "", false
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	switch setting {
	case SettingMode:
		for _, entry := range modeList() {
			if wanted == normalize(entry.key) || wanted == normalize(entry.label) {
				return entry.key, true
			}
		}
	case SettingModel:
		for _, entry := range s.catalog.models {
			names := []string{entry.value, entry.display, buttonLabel(entry), entry.resolved}

			for _, candidate := range names {
				if candidate != "" && wanted == normalize(candidate) {
					return entry.value, true
				}
			}
		}
	case SettingEffort:
		entry, found := s.currentEntry()
		if !found {
			return "", false
		}

		for _, level := range entry.levels {
			if wanted == normalize(level) {
				return level, true
			}
		}
	}

	return "", false
}

func (s *Session) Change(setting Setting, key string) (string, error) {
	switch setting {
	case SettingMode:
		return s.changeMode(key)
	case SettingModel:
		return s.changeModel(key)
	case SettingEffort:
		return s.changeEffort(key)
	}

	return "", fmt.Errorf("%w: %s", errUnknownKey, key)
}

func (s *Session) changeMode(key string) (string, error) {
	_, err := s.call(map[string]any{keySubtype: "set_permission_mode", "mode": key})
	if err != nil {
		return "", err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.setMode(key)

	return modeLabel(key), nil
}

func (s *Session) changeModel(key string) (string, error) {
	_, err := s.call(map[string]any{keySubtype: "set_model", keyModel: key})
	if err != nil {
		return "", err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.catalog.modelKey = key

	return s.modelLabel(), nil
}

func (s *Session) changeEffort(key string) (string, error) {
	_, err := s.call(map[string]any{
		keySubtype: "apply_flag_settings", "settings": map[string]any{"effortLevel": key},
	})
	if err != nil {
		return "", err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.catalog.effort = key

	return key, nil
}

func (s *Session) setMode(mode string) {
	if mode == modePlan && s.catalog.mode != modePlan {
		s.catalog.prePlan = s.catalog.mode
	}

	s.catalog.mode = mode
}

func (s *Session) currentEntry() (modelEntry, bool) {
	for _, entry := range s.catalog.models {
		if entry.value == s.catalog.modelKey {
			return entry, true
		}
	}

	return modelEntry{
		value: "", resolved: "", display: "", description: "", levels: nil, effort: false,
	}, false
}

func (s *Session) modelLabel() string {
	entry, found := s.currentEntry()
	if !found {
		return s.catalog.modelKey
	}

	if entry.value == modeDefault {
		if short, _, cut := strings.Cut(entry.description, descCut); cut && short != "" {
			return short
		}
	}

	return entry.display
}

func buttonLabel(entry modelEntry) string {
	if entry.value == "" {
		return ""
	}

	return strings.ToUpper(entry.value[:1]) + entry.value[1:]
}

func modeLabel(mode string) string {
	for _, entry := range modeList() {
		if entry.key == mode {
			return entry.label
		}
	}

	if label, found := extraMode(mode); found {
		return label
	}

	return mode
}

func normalize(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), ""))
}
