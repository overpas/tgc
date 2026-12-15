package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/overpas/tgc/internal/store"
)

const (
	settingsUsage = "Use tgc settings to list the settings, " +
		"or tgc settings <name> <value> to change one."
	changeWords = 2
)

func settings(term terminal, args []string) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	switch len(args) {
	case 0:
		return listSettings(term, dir)
	case changeWords:
		return changeSetting(term, dir, args[0], args[1])
	}

	return notice(settingsUsage)
}

func listSettings(term terminal, dir store.Dir) error {
	current, err := dir.LoadSettings()
	if err != nil {
		return settingNotice(err)
	}

	lines := current.Lines()
	text := make([]string, 0, len(lines))

	for _, line := range lines {
		text = append(text, line.Name+": "+line.Value)
	}

	return say(term, strings.Join(text, "\n"))
}

func changeSetting(term terminal, dir store.Dir, name, value string) error {
	line, err := dir.ChangeSetting(name, value)
	if err != nil {
		return settingNotice(err)
	}

	return say(term, line.Name+": "+line.Value)
}

func settingNotice(err error) error {
	setting, isSetting := errors.AsType[store.SettingError](err)
	if isSetting {
		return notice(setting.Detail)
	}

	return err
}
