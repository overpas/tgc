package owned

import (
	"errors"
	"fmt"
	"strings"

	"github.com/overpas/tgc/internal/wire"
)

const (
	fullPrefix   = "claude-"
	modeDefault  = "default"
	modelDefault = "default"
	modePlan     = "plan"
	keyModel     = "model"
	noEffort     = "default"
	descCut      = " · "
)

var errUnknownSetting = errors.New("this setting is not known")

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

type SettingState struct {
	Current    string
	ModelLabel string
	Choices    []Choice
}

type SettingLabels struct {
	Model  string
	Effort string
	Mode   string
}

type modelEntry struct {
	value          string
	resolved       string
	display        string
	description    string
	levels         []string
	supportsEffort bool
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

func (s *Session) loadStart(body wire.Node) {
	items := body.Key("models").List()
	models := make([]modelEntry, 0, len(items))

	for _, item := range items {
		listed := item.Key("supportedEffortLevels").List()
		levels := make([]string, 0, len(listed))

		for _, level := range listed {
			levels = append(levels, level.Text())
		}

		models = append(models, modelEntry{
			value:          item.Key("value").Text(),
			resolved:       item.Key("resolvedModel").Text(),
			display:        item.Key("displayName").Text(),
			description:    item.Key("description").Text(),
			levels:         levels,
			supportsEffort: item.Key("supportsEffort").Bool(),
		})
	}

	s.mutex.Lock()
	s.catalog.models = models
	s.catalog.mode = body.Key("current_permission_mode").Text()
	s.mutex.Unlock()

	s.setCommands(body.Key("commands"))
}

func (s *Session) refreshSettings() error {
	body, err := s.call(map[string]any{keySubtype: "get_settings"}, nil)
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

	s.catalog.modelKey = s.catalog.valueOf(applied.Key(keyModel).Text())

	return nil
}

func (s *Session) SettingLabels() SettingLabels {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	labels := SettingLabels{
		Model: s.catalog.modelLabel(), Effort: "", Mode: ModeLabel(s.catalog.mode),
	}

	entry, found := s.catalog.currentEntry()
	if found && entry.supportsEffort {
		labels.Effort = s.catalog.effort
	}

	return labels
}

func (s *Session) Setting(setting Setting) (SettingState, error) {
	switch setting {
	case SettingMode:
		return s.modeState(), nil
	case SettingModel:
		return s.modelState(), nil
	case SettingEffort:
		return s.effortState()
	}

	return SettingState{Current: "", ModelLabel: "", Choices: nil}, unknownSetting(setting)
}

func unknownSetting(setting Setting) error {
	return fmt.Errorf("%w: %d", errUnknownSetting, setting)
}

func (s *Session) modeState() SettingState {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	choices := make([]Choice, 0, len(modeList()))

	for _, entry := range modeList() {
		choices = append(choices, Choice{
			Key: entry.key, Label: entry.label, Line: entry.label + ": " + entry.description,
			Current: entry.key == s.catalog.mode,
		})
	}

	return SettingState{Current: ModeLabel(s.catalog.mode), ModelLabel: "", Choices: choices}
}

func (s *Session) modelState() SettingState {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	current, _ := s.catalog.currentEntry()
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

	return SettingState{Current: s.catalog.modelLabel(), ModelLabel: "", Choices: choices}
}

func (s *Session) effortState() (SettingState, error) {
	err := s.refreshSettings()
	if err != nil {
		return SettingState{Current: "", ModelLabel: "", Choices: nil}, err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	state := SettingState{Current: "", ModelLabel: s.catalog.modelLabel(), Choices: nil}

	entry, found := s.catalog.currentEntry()
	if !found || !entry.supportsEffort {
		return state, nil
	}

	state.Current = s.catalog.effort
	if state.Current == "" {
		state.Current = noEffort
	}

	for _, level := range entry.levels {
		state.Choices = append(state.Choices, Choice{
			Key: level, Label: level, Line: "", Current: level == s.catalog.effort,
		})
	}

	return state, nil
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
		entry, found := s.catalog.currentEntry()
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

	return "", unknownSetting(setting)
}

func (s *Session) changeMode(key string) (string, error) {
	_, err := s.call(
		map[string]any{keySubtype: "set_permission_mode", "mode": key},
		func(wire.Node) {
			s.mutex.Lock()
			defer s.mutex.Unlock()

			s.catalog.setMode(key)
		},
	)
	if err != nil {
		return "", err
	}

	return ModeLabel(key), nil
}

func (s *Session) changeModel(key string) (string, error) {
	_, err := s.call(
		map[string]any{keySubtype: "set_model", keyModel: key},
		func(wire.Node) {
			s.mutex.Lock()
			defer s.mutex.Unlock()

			s.catalog.modelKey = key
		},
	)
	if err != nil {
		return "", err
	}

	_ = s.refreshSettings()

	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.catalog.modelLabel(), nil
}

func (s *Session) changeEffort(key string) (string, error) {
	_, err := s.call(
		map[string]any{
			keySubtype: "apply_flag_settings", "settings": map[string]any{"effortLevel": key},
		},
		func(wire.Node) {
			s.mutex.Lock()
			defer s.mutex.Unlock()

			s.catalog.effort = key
		},
	)
	if err != nil {
		return "", err
	}

	return key, nil
}

func (c *catalog) setMode(mode string) {
	if mode == modePlan && c.mode != modePlan {
		c.prePlan = c.mode
	}

	c.mode = mode
}

func (c *catalog) currentEntry() (modelEntry, bool) {
	for _, entry := range c.models {
		if entry.value == c.modelKey {
			return entry, true
		}
	}

	return modelEntry{
		value: "", resolved: "", display: "", description: "", levels: nil, supportsEffort: false,
	}, false
}

func (c *catalog) modelLabel() string {
	entry, found := c.currentEntry()
	if !found {
		return c.modelKey
	}

	if entry.value == modelDefault {
		if short, _, cut := strings.Cut(entry.description, descCut); cut && short != "" {
			return short
		}
	}

	return entry.display
}

func (c *catalog) valueOf(reported string) string {
	resolved := ""

	for _, entry := range c.models {
		if entry.value == reported {
			return entry.value
		}

		if entry.resolved == "" || entry.resolved != reported {
			continue
		}

		if resolved == "" || resolved == modelDefault {
			resolved = entry.value
		}
	}

	if resolved == "" {
		return reported
	}

	return resolved
}

func buttonLabel(entry modelEntry) string {
	if entry.value == "" {
		return ""
	}

	return strings.ToUpper(entry.value[:1]) + entry.value[1:]
}

func ModeLabel(mode string) string {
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
