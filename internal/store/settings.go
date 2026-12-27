package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	settingsLockFile   = "settings.lock"
	settingsLockWait   = 2 * time.Second
	settingsLockPoll   = 10 * time.Millisecond
	minFolders         = 1
	maxFolders         = 100
	foldersName        = "folders"
	keepDaysName       = "keep-days"
	keepDaysOldName    = "keep days"
	keepNever          = "never"
	voiceAnswersName   = "voice-answers"
	readableTitlesName = "readable-titles"
	switchOn           = "on"
	switchOff          = "off"
	minKeepDays        = 1
	maxKeepDays        = 365
	openAtDeskName     = "open-at-desk"
	openInTerminal     = "terminal"
	openInDesktopApp   = "desktop-app"
)

var (
	errSetting      = errors.New("invalid setting")
	errSettingsBusy = errors.New("another tgc process is changing the settings, try again")
)

type SettingError struct {
	Detail string
}

func (e SettingError) Error() string {
	return errSetting.Error() + ": " + e.Detail
}

func SettingMessage(err error) (string, bool) {
	setting, isSetting := errors.AsType[SettingError](err)
	if !isSetting {
		return "", false
	}

	return setting.Detail, true
}

type Settings struct {
	Folders         int
	KeepDays        int
	KeepForever     bool
	OpensDesktopApp bool
	ReadableTitles  bool
	VoiceAnswers    bool
}

func (s Settings) DeletionDay(ended time.Time) (time.Time, bool) {
	if s.KeepForever {
		return time.Time{}, false
	}

	return ended.AddDate(0, 0, s.KeepDays), true
}

type SettingLine struct {
	Name  string
	Value string
}

func (s SettingLine) String() string {
	return s.Name + ": " + s.Value
}

type SettingChoices struct {
	Name   string
	Hint   string
	Common []string
}

type setting struct {
	name     string
	oldNames []string
	fallback string
	hint     string
	common   []string
	apply    func(target *Settings, value string) error
	current  func(s Settings) string
}

func settingTable() []setting {
	return []setting{
		foldersSetting(), keepDaysSetting(), openAtDeskSetting(),
		readableTitlesSetting(), voiceAnswersSetting(),
	}
}

func foldersSetting() setting {
	return setting{
		name:     foldersName,
		oldNames: nil,
		fallback: "10",
		hint: fmt.Sprintf(
			"Tap a value or send a whole number from %d to %d.", minFolders, maxFolders,
		),
		common: []string{"5", "10", "20", "50"},
		apply: func(target *Settings, value string) error {
			folders, err := strconv.Atoi(value)
			if err != nil || folders < minFolders || folders > maxFolders {
				return SettingError{Detail: fmt.Sprintf(
					"%s must be a whole number from %d to %d, not %q",
					foldersName, minFolders, maxFolders, value,
				)}
			}

			target.Folders = folders

			return nil
		},
		current: func(s Settings) string { return strconv.Itoa(s.Folders) },
	}
}

func keepDaysSetting() setting {
	return setting{
		name:     keepDaysName,
		oldNames: []string{keepDaysOldName},
		fallback: "14",
		hint: fmt.Sprintf(
			"Tap a value or send a whole number from %d to %d, or %s.",
			minKeepDays, maxKeepDays, keepNever,
		),
		common: []string{"7", "14", "30", "90", keepNever},
		apply: func(target *Settings, value string) error {
			if value == keepNever {
				target.KeepForever = true

				return nil
			}

			days, err := strconv.Atoi(value)
			if err != nil || days < minKeepDays || days > maxKeepDays {
				return SettingError{Detail: fmt.Sprintf(
					"%s must be a whole number from %d to %d, or %s, not %q",
					keepDaysName, minKeepDays, maxKeepDays, keepNever, value,
				)}
			}

			target.KeepDays = days
			target.KeepForever = false

			return nil
		},
		current: func(s Settings) string {
			if s.KeepForever {
				return keepNever
			}

			return strconv.Itoa(s.KeepDays)
		},
	}
}

func openAtDeskSetting() setting {
	return setting{
		name:     openAtDeskName,
		oldNames: nil,
		fallback: openInTerminal,
		hint:     fmt.Sprintf("Tap a value or send %s or %s.", openInTerminal, openInDesktopApp),
		common:   []string{openInTerminal, openInDesktopApp},
		apply: func(target *Settings, value string) error {
			if value != openInTerminal && value != openInDesktopApp {
				return SettingError{Detail: fmt.Sprintf(
					"%s must be %s or %s, not %q",
					openAtDeskName, openInTerminal, openInDesktopApp, value,
				)}
			}

			target.OpensDesktopApp = value == openInDesktopApp

			return nil
		},
		current: func(s Settings) string {
			if s.OpensDesktopApp {
				return openInDesktopApp
			}

			return openInTerminal
		},
	}
}

func readableTitlesSetting() setting {
	return switchSetting(
		readableTitlesName, switchOn, "Tap a value or send on or off.",
		func(s *Settings) *bool { return &s.ReadableTitles },
	)
}

func voiceAnswersSetting() setting {
	return switchSetting(
		voiceAnswersName, switchOff, "Tap a value.",
		func(s *Settings) *bool { return &s.VoiceAnswers },
	)
}

func switchSetting(name, fallback, hint string, field func(s *Settings) *bool) setting {
	return setting{
		name:     name,
		oldNames: nil,
		fallback: fallback,
		hint:     hint,
		common:   []string{switchOn, switchOff},
		apply: func(target *Settings, value string) error {
			if value != switchOn && value != switchOff {
				return SettingError{Detail: fmt.Sprintf(
					"%s must be %s or %s, not %q", name, switchOn, switchOff, value,
				)}
			}

			*field(target) = value == switchOn

			return nil
		},
		current: func(s Settings) string {
			if *field(&s) {
				return switchOn
			}

			return switchOff
		},
	}
}

func (e setting) answersTo(name string) bool {
	return e.name == name || slices.Contains(e.oldNames, name)
}

func findSetting(table []setting, name string) (setting, bool) {
	for _, entry := range table {
		if entry.answersTo(name) {
			return entry, true
		}
	}

	return emptySetting(), false
}

func emptySetting() setting {
	return setting{
		name: "", oldNames: nil, fallback: "", hint: "", common: nil, apply: nil, current: nil,
	}
}

func defaultSettings() Settings {
	settings := Settings{
		Folders: 0, KeepDays: 0, KeepForever: false,
		OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
	}

	for _, entry := range settingTable() {
		_ = entry.apply(&settings, entry.fallback)
	}

	return settings
}

func unknownSettingError(name string) SettingError {
	names := make([]string, 0, len(settingTable()))
	for _, entry := range settingTable() {
		names = append(names, entry.name)
	}

	return SettingError{Detail: fmt.Sprintf(
		"unknown setting %q. The settings are %s", name, strings.Join(names, ", "),
	)}
}

func ReadSettings(content string) (Settings, error) {
	settings := defaultSettings()
	table := settingTable()

	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		name, value, found := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)

		entry, known := findSetting(table, name)
		if !found || !known {
			return Settings{}, SettingError{Detail: fmt.Sprintf("unknown line %q", line)}
		}

		err := entry.apply(&settings, value)
		if err != nil {
			return Settings{}, err
		}
	}

	return settings, nil
}

func (s Settings) Lines() []SettingLine {
	table := settingTable()
	lines := make([]SettingLine, 0, len(table))

	for _, entry := range table {
		lines = append(lines, SettingLine{Name: entry.name, Value: entry.current(s)})
	}

	return lines
}

func (s Settings) Value(name string) string {
	entry, found := findSetting(settingTable(), name)
	if !found {
		return ""
	}

	return entry.current(s)
}

func settingNamed(name string) (setting, error) {
	entry, found := findSetting(settingTable(), name)
	if !found || entry.name != name {
		return emptySetting(), unknownSettingError(name)
	}

	return entry, nil
}

func ChoicesOf(name string) (SettingChoices, error) {
	entry, err := settingNamed(name)
	if err != nil {
		return SettingChoices{Name: "", Hint: "", Common: nil}, err
	}

	return SettingChoices{Name: entry.name, Hint: entry.hint, Common: entry.common}, nil
}

func (d Dir) SettingsContent() (string, error) {
	data, err := os.ReadFile(filepath.Join(d.path, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read the settings: %w", err)
	}

	return string(data), nil
}

func (d Dir) LoadSettings() (Settings, error) {
	content, err := d.SettingsContent()
	if err != nil {
		return Settings{}, err
	}

	return ReadSettings(content)
}

func (d Dir) ChangeSetting(name, value string) (SettingLine, error) {
	value = strings.TrimSpace(value)

	entry, err := settingNamed(name)
	if err != nil {
		return SettingLine{}, err
	}

	scratch := defaultSettings()

	err = entry.apply(&scratch, value)
	if err != nil {
		return SettingLine{}, err
	}

	err = d.make()
	if err != nil {
		return SettingLine{}, err
	}

	lock, err := d.lockSettings()
	if err != nil {
		return SettingLine{}, err
	}

	defer func() { _ = lock.Release() }()

	content, err := d.SettingsContent()
	if err != nil {
		return SettingLine{}, err
	}

	value = entry.current(scratch)
	changed := replaceSettingLine(content, entry, SettingLine{Name: entry.name, Value: value}.String())

	_, err = ReadSettings(changed)
	if err != nil {
		return SettingLine{}, err
	}

	err = d.writeAtomic(settingsFile, []byte(changed))
	if err != nil {
		return SettingLine{}, err
	}

	return SettingLine{Name: entry.name, Value: value}, nil
}

func replaceSettingLine(content string, entry setting, line string) string {
	var lines []string
	if content != "" {
		lines = strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	}

	result := make([]string, 0, len(lines)+1)
	placed := false

	for _, existing := range lines {
		lineName, _, found := strings.Cut(existing, ":")
		if !found || !entry.answersTo(strings.TrimSpace(lineName)) {
			result = append(result, existing)

			continue
		}

		if !placed {
			result = append(result, line)
			placed = true
		}
	}

	if !placed {
		result = append(result, line)
	}

	return strings.Join(result, "\n") + "\n"
}

func (d Dir) lockSettings() (*Lock, error) {
	deadline := time.Now().Add(settingsLockWait)

	for {
		lock, err := d.lockFile(settingsLockFile)
		if !errors.Is(err, errFileLocked) {
			return lock, err
		}

		if time.Now().After(deadline) {
			return nil, errSettingsBusy
		}

		time.Sleep(settingsLockPoll)
	}
}

func (d Dir) EnsureSettings() error {
	_, err := os.Stat(filepath.Join(d.path, settingsFile))
	if err == nil {
		return nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check the settings: %w", err)
	}

	line := SettingLine{Name: foldersName, Value: defaultSettings().Value(foldersName)}

	return d.writeAtomic(settingsFile, []byte(line.String()+"\n"))
}
