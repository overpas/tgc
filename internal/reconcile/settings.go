package reconcile

import (
	"context"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	settingsPrefix       = "s:"
	settingsDataFields   = 2
	settingsChangeWords  = 2
	settingsTitle        = "Settings"
	settingsCancelButton = "Cancel"
	notChangedText       = " Not changed."
	settingsMainOnlyText = "Send /settings in the Main chat."
	settingsUsageText    = "Send /settings, /settings NAME or /settings NAME VALUE."
	badSettingsFileText  = "The settings file has a bad line, so tgc keeps the values in use. "
	settingsKindName     = 'n'
	settingsKindValue    = 'v'
	settingsKindCancel   = 'c'
)

type SettingsFiles interface {
	SettingsContent() (string, error)
	ChangeSetting(name, value string) (store.SettingLine, error)
}

type settingsMessage struct {
	key      string
	receipt  *bot.Receipt
	valuesOf string
}

func (m *settingsMessage) isList() bool {
	return m.valuesOf == ""
}

type settingsWait struct {
	key  string
	name string
}

type settingsState struct {
	inUse   store.Settings
	content string
	open    *settingsMessage
	wait    *settingsWait
}

func newSettingsState(inUse store.Settings) settingsState {
	return settingsState{inUse: inUse, content: "", open: nil, wait: nil}
}

func settingErrorText(err error) string {
	detail, isSetting := store.SettingMessage(err)
	if isSetting {
		return detail
	}

	return "Cannot change the setting: " + err.Error()
}

func (l *loop) reloadSettings() {
	content, err := l.options.SettingsFiles.SettingsContent()
	if err != nil || content == l.settings.content {
		return
	}

	l.settings.content = content

	parsed, err := store.ReadSettings(content)
	if err != nil {
		l.sendNotice(l.mainTopic(), badSettingsFileText+settingErrorText(err))

		return
	}

	l.settings.inUse = parsed
}

func (l *loop) applySetting(name, value string) (string, bool) {
	line, err := l.options.SettingsFiles.ChangeSetting(name, value)
	if err != nil {
		return settingErrorText(err), false
	}

	l.reloadSettings()

	return line.String() + ".", true
}

func (l *loop) handleSettingsCommand(message bot.Message) bool {
	reply := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	if message.ChatID != l.mainChat() {
		if !l.inGroupChat(message.ChatID) {
			return false
		}

		l.sendNotice(reply, settingsMainOnlyText)

		return true
	}

	words := strings.Fields(commandArgs(message.Text))

	switch len(words) {
	case 0:
		l.showSettings()
	case 1:
		l.showSettingValues(words[0])
	case settingsChangeWords:
		text, _ := l.applySetting(words[0], words[1])

		l.sendNotice(reply, text)
	default:
		l.sendNotice(reply, settingsUsageText)
	}

	return true
}

func (l *loop) showSettings() {
	lines := l.settings.inUse.Lines()
	texts := make([]string, 0, len(lines)+1)
	rows := make([][]bot.Button, 0, len(lines))
	key, _ := l.newButtonKey()

	texts = append(texts, settingsTitle)

	for index, line := range lines {
		texts = append(texts, line.String())
		data := settingData(key, settingsKindName, index)
		rows = append(rows, []bot.Button{{Text: line.Name, Data: data}})
	}

	l.sendSettingsMessage(key, "", strings.Join(texts, "\n"), rows)
}

func settingData(key string, kind rune, index int) string {
	return settingsPrefix + key + ":" + string(kind) + strconv.Itoa(index)
}

func (l *loop) sendSettingsMessage(key, name, text string, rows [][]bot.Button) {
	main := l.mainTopic()

	receipt := l.sendOutgoing(bot.Outgoing{
		ChatID: main.chatID, ThreadID: main.threadID, Text: text,
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0, Rows: rows,
	})

	l.settings.open = &settingsMessage{key: key, receipt: receipt, valuesOf: name}
}

func (l *loop) valuesView(key string, choices store.SettingChoices) (string, [][]bot.Button) {
	current := l.settings.inUse.Value(choices.Name)
	buttons := make([]bot.Button, 0, len(choices.Common))

	for index, value := range choices.Common {
		label := value
		if value == current {
			label = checkMark + value
		}

		data := settingData(key, settingsKindValue, index)
		buttons = append(buttons, bot.Button{Text: label, Data: data})
	}

	cancel := bot.Button{Text: settingsCancelButton, Data: settingData(key, settingsKindCancel, 0)}
	rows := [][]bot.Button{buttons, {cancel}}

	header := store.SettingLine{Name: choices.Name, Value: current}.String()

	return header + "\n" + choices.Hint, rows
}

func (l *loop) showSettingValues(name string) {
	choices, err := store.ChoicesOf(name)
	if err != nil {
		l.sendNotice(l.mainTopic(), settingErrorText(err))

		return
	}

	key, _ := l.newButtonKey()
	text, rows := l.valuesView(key, choices)

	l.sendSettingsMessage(key, name, text, rows)

	l.settings.wait = &settingsWait{key: key, name: name}
}

func (l *loop) reviseSettings(message *settingsMessage, text string, rows [][]bot.Button) {
	if message.receipt == nil {
		return
	}

	err := l.sends.Revise(message.receipt, bot.Revision{
		Text: text, Rows: rows, Format: bot.FormatPlain,
	})
	if err != nil {
		l.reportf("Cannot edit the settings message: %v", err)
	}
}

func (l *loop) endSettingsMessage(key, text string) {
	message := l.settings.open
	if message == nil || message.key != key {
		return
	}

	l.settings.open = nil

	l.reviseSettings(message, text, nil)
}

func (l *loop) endWaitOnForeignTap(callback bot.Callback) {
	wait := l.settings.wait
	if wait != nil && !strings.HasPrefix(callback.Data, settingsPrefix+wait.key+":") {
		l.settings.wait = nil
	}
}

func (l *loop) endWaitOnCommand() {
	l.settings.wait = nil
}

func (l *loop) takeSettingsValue(message bot.Message) bool {
	wait := l.settings.wait
	if wait == nil {
		return false
	}

	if message.Text == "" {
		l.settings.wait = nil

		return false
	}

	text, changed := l.applySetting(wait.name, strings.TrimSpace(message.Text))
	if changed {
		l.settings.wait = nil

		l.endSettingsMessage(wait.key, text)
	}

	l.sendNotice(l.mainTopic(), text)

	return true
}

func (l *loop) tapSettings(ctx context.Context, callback bot.Callback) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, settingsPrefix), ":")

	message := l.settings.open
	if message == nil || message.key != fields[0] || len(fields) != settingsDataFields ||
		callback.ChatID != l.mainChat() || fields[1] == "" {
		l.answer(ctx, callback.ID, choiceClosedText)

		return
	}

	index, err := strconv.Atoi(fields[1][1:])
	if err != nil {
		l.answer(ctx, callback.ID, "")

		return
	}

	l.answer(ctx, callback.ID, "")

	kind := rune(fields[1][0])

	switch {
	case kind == settingsKindName && message.isList():
		l.tapSettingName(fields[0], message, index)
	case kind == settingsKindValue && !message.isList():
		l.tapSettingValue(fields[0], message, index)
	case kind == settingsKindCancel && !message.isList():
		l.settings.wait = nil

		line := store.SettingLine{Name: message.valuesOf, Value: l.settings.inUse.Value(message.valuesOf)}

		l.endSettingsMessage(fields[0], line.String()+"."+notChangedText)
	}
}

func (l *loop) tapSettingName(key string, message *settingsMessage, index int) {
	lines := l.settings.inUse.Lines()
	if index < 0 || index >= len(lines) {
		return
	}

	choices, err := store.ChoicesOf(lines[index].Name)
	if err != nil {
		return
	}

	message.valuesOf = choices.Name
	text, rows := l.valuesView(key, choices)

	l.reviseSettings(message, text, rows)

	l.settings.wait = &settingsWait{key: key, name: choices.Name}
}

func (l *loop) tapSettingValue(key string, message *settingsMessage, index int) {
	choices, err := store.ChoicesOf(message.valuesOf)
	if err != nil || index < 0 || index >= len(choices.Common) {
		return
	}

	text, changed := l.applySetting(message.valuesOf, choices.Common[index])
	if !changed {
		l.sendNotice(l.mainTopic(), text)

		return
	}

	l.settings.wait = nil

	l.endSettingsMessage(key, text)
}
