package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	settingsLockFile = "settings.lock"
	minFolders       = 1
	maxFolders       = 100
	defaultFolders   = 10
	foldersName      = "folders"
	keepDaysName     = "keep-days"
	keepDaysOldName  = "keep days"
	keepNever        = "never"
	minKeepDays      = 1
	maxKeepDays      = 365
	defaultKeep      = 14
)

var errSetting = errors.New("invalid setting")

type SettingError struct {
	Detail string
}

func (e SettingError) Error() string {
	return errSetting.Error() + ": " + e.Detail
}

type Settings struct {
	Folders     int
	KeepDays    int
	KeepForever bool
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

type SettingChoices struct {
	Name   string
	Hint   string
	Common []string
}

type setting struct {
	name     string
	oldNames []string
	hint     string
	common   []string
	apply    func(target *Settings, value string) error
	current  func(s Settings) string
}

func settingTable() []setting {
	return []setting{
		{
			name:     foldersName,
			oldNames: nil,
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
		},
		{
			name:     keepDaysName,
			oldNames: []string{keepDaysOldName},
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

	return setting{name: "", oldNames: nil, hint: "", common: nil, apply: nil, current: nil}, false
}

func defaultSettings() Settings {
	return Settings{Folders: defaultFolders, KeepDays: defaultKeep, KeepForever: false}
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

func ChoicesOf(name string) (SettingChoices, error) {
	entry, found := findSetting(settingTable(), name)
	if !found || entry.name != name {
		return SettingChoices{Name: "", Hint: "", Common: nil}, unknownSettingError(name)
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

	entry, found := findSetting(settingTable(), name)
	if !found || entry.name != name {
		return SettingLine{}, unknownSettingError(name)
	}

	scratch := defaultSettings()

	err := entry.apply(&scratch, value)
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

	changed := replaceSettingLine(content, entry, entry.name+": "+value)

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
	file, err := os.OpenFile(
		filepath.Join(d.path, settingsLockFile), os.O_CREATE|os.O_RDWR, fileMode,
	)
	if err != nil {
		return nil, fmt.Errorf("open the settings lock file: %w", err)
	}

	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
	if err != nil {
		_ = file.Close()

		return nil, fmt.Errorf("lock the settings lock file: %w", err)
	}

	return &Lock{file: file}, nil
}
