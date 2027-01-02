package reconcile

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	pickerPrefix       = "m:"
	pickerFields       = 2
	modeRowSize        = 2
	choiceRowSize      = 3
	pickerGoneText     = "The session is not running."
	commandMode        = "mode"
	commandModel       = "model"
	commandEffort      = "effort"
	cannotChangePrefix = "Cannot change the "
)

type picker struct {
	topic   topicKey
	session sessionSettings
	setting owned.Setting
	keys    []string
	receipt *bot.Receipt
	used    bool
}

func settingOf(command string) (owned.Setting, bool) {
	switch command {
	case commandMode:
		return owned.SettingMode, true
	case commandModel:
		return owned.SettingModel, true
	case commandEffort:
		return owned.SettingEffort, true
	}

	return owned.SettingMode, false
}

func subjectOf(setting owned.Setting) string {
	switch setting {
	case owned.SettingMode:
		return commandMode
	case owned.SettingModel:
		return commandModel
	case owned.SettingEffort:
		return commandEffort
	}

	return ""
}

func titled(subject string) string {
	return strings.ToUpper(subject[:1]) + subject[1:]
}

func commandArgs(text string) string {
	_, args, _ := strings.Cut(strings.TrimSpace(text), " ")

	return strings.TrimSpace(args)
}

func (l *loop) showPicker(
	topic topicKey, session sessionSettings, setting owned.Setting, args string,
) {
	subject := subjectOf(setting)

	if args != "" {
		key, found := session.Match(setting, args)
		if found {
			l.sendNotice(topic, applyChoice(session, setting, key))
			l.refreshStatusLine(topic)

			return
		}
	}

	state, err := session.Setting(setting)
	if err != nil {
		l.sendNotice(topic, "Cannot read the "+subject+": "+err.Error())

		return
	}

	if setting == owned.SettingEffort && len(state.Choices) == 0 {
		l.sendNotice(topic, state.ModelLabel+" has no effort setting.")

		return
	}

	key, _ := l.newButtonKey()
	text, rows, keys := pickerMarkup(setting, key, state)

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: topic.chatID, ThreadID: topic.threadID, Text: text,
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a choice: %v", err)

		return
	}

	l.pickers[key] = &picker{
		topic: topic, session: session, setting: setting, keys: keys, receipt: receipt, used: false,
	}
}

func (l *loop) dropPickers(session sessionSettings) {
	maps.DeleteFunc(l.pickers, func(_ string, chosen *picker) bool {
		return chosen.session == session
	})
}

func pickerMarkup(
	setting owned.Setting, key string, state owned.SettingState,
) (string, [][]bot.Button, []string) {
	lines := []string{titled(subjectOf(setting)) + ": " + state.Current}
	keys := make([]string, 0, len(state.Choices))
	rowSize := choiceRowSize

	if setting == owned.SettingMode {
		rowSize = modeRowSize
	}

	rows := make([][]bot.Button, 0)

	for index, choice := range state.Choices {
		if choice.Line != "" {
			lines = append(lines, choice.Line)
		}

		label := choice.Label
		if choice.Current {
			label = checkMark + label
		}

		if index%rowSize == 0 {
			rows = append(rows, nil)
		}

		last := len(rows) - 1
		rows[last] = append(rows[last], bot.Button{
			Text: label, Data: pickerPrefix + key + ":" + strconv.Itoa(index),
		})

		keys = append(keys, choice.Key)
	}

	return strings.Join(lines, "\n"), rows, keys
}

func applyChoice(session sessionSettings, setting owned.Setting, key string) string {
	label, err := session.Change(setting, key)
	if err != nil {
		return cannotChangePrefix + subjectOf(setting) + ": " + err.Error()
	}

	return titled(subjectOf(setting)) + ": " + label + "."
}

func (l *loop) tapPicker(ctx context.Context, callback bot.Callback) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, pickerPrefix), ":")

	chosen, found := l.pickers[fields[0]]
	if !found || len(fields) != pickerFields || chosen.topic.chatID != callback.ChatID {
		l.answer(ctx, callback.ID, pickerGoneText)

		return
	}

	if chosen.used {
		l.answer(ctx, callback.ID, choiceClosedText)

		return
	}

	index, err := strconv.Atoi(fields[1])
	if err != nil || index < 0 || index >= len(chosen.keys) {
		l.answer(ctx, callback.ID, "")

		return
	}

	l.answer(ctx, callback.ID, "")

	chosen.used = true

	text := applyChoice(chosen.session, chosen.setting, chosen.keys[index])
	l.refreshStatusLine(chosen.topic)

	err = l.sends.Revise(chosen.receipt, bot.Revision{
		Text: text, Rows: nil, Format: bot.FormatPlain,
	})
	if err != nil {
		l.reportf("Cannot edit the choice message: %v", err)
	}
}
