package reconcile

import (
	"context"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	pickerPrefix    = "m:"
	pickerFields    = 2
	modeRowSize     = 2
	choiceRowSize   = 3
	pickerGoneText  = "The session is not running."
	commandMode     = "mode"
	commandModel    = "model"
	commandEffort   = "effort"
	modeSubject     = "mode"
	modelSubject    = "model"
	effortSubject   = "effort"
	cannotChangeFmt = "Cannot change the "
)

type picker struct {
	live    *liveSession
	setting owned.Setting
	keys    []string
	receipt *bot.Receipt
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
		return modeSubject
	case owned.SettingModel:
		return modelSubject
	case owned.SettingEffort:
	}

	return effortSubject
}

func titled(subject string) string {
	return strings.ToUpper(subject[:1]) + subject[1:]
}

func commandArgs(text string) string {
	_, args, _ := strings.Cut(strings.TrimSpace(text), " ")

	return strings.TrimSpace(args)
}

func (l *loop) showPicker(live *liveSession, setting owned.Setting, args string) {
	subject := subjectOf(setting)

	if args != "" {
		key, found := live.session.Match(setting, args)
		if found {
			l.send(live.key.chatID, live.key.threadID, l.applyChoice(live.session, setting, key))

			return
		}
	}

	options, err := live.session.Options(setting)
	if err != nil {
		l.send(live.key.chatID, live.key.threadID, "Cannot read the "+subject+": "+err.Error())

		return
	}

	if setting == owned.SettingEffort && len(options.Choices) == 0 {
		l.send(live.key.chatID, live.key.threadID, options.Model+" has no effort setting.")

		return
	}

	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)
	text, rows, keys := pickerMarkup(setting, key, options)

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: text,
		Markdown: false, Urgent: true, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a choice: %v", err)

		return
	}

	l.pickers[key] = &picker{live: live, setting: setting, keys: keys, receipt: receipt}
}

func pickerMarkup(
	setting owned.Setting, key string, options owned.Options,
) (string, [][]bot.Button, []string) {
	lines := []string{titled(subjectOf(setting)) + ": " + options.Current}
	keys := make([]string, 0, len(options.Choices))
	rowSize := choiceRowSize

	if setting == owned.SettingMode {
		rowSize = modeRowSize
	}

	rows := make([][]bot.Button, 0)

	for index, choice := range options.Choices {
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

func (l *loop) applyChoice(session *owned.Session, setting owned.Setting, key string) string {
	label, err := session.Change(setting, key)
	if err != nil {
		return cannotChangeFmt + subjectOf(setting) + ": " + err.Error()
	}

	return titled(subjectOf(setting)) + ": " + label + "."
}

func (l *loop) tapPicker(ctx context.Context, callback bot.Callback) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, pickerPrefix), ":")

	chosen, found := l.pickers[fields[0]]
	if !found || len(fields) != pickerFields || l.live[chosen.live.key] != chosen.live {
		l.answer(ctx, callback.ID, pickerGoneText)

		return
	}

	index, err := strconv.Atoi(fields[1])
	if err != nil || index < 0 || index >= len(chosen.keys) {
		l.answer(ctx, callback.ID, "")

		return
	}

	l.answer(ctx, callback.ID, "")

	text := l.applyChoice(chosen.live.session, chosen.setting, chosen.keys[index])

	err = l.sends.Revise(chosen.receipt, bot.Revision{
		Text: text, Rows: nil, Formatted: false, Urgent: true,
	})
	if err != nil {
		l.reportf("Cannot edit the choice message: %v", err)
	}
}
