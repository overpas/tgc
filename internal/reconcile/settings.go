package reconcile

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	cancelButton         = "Cancel"
	notChangedText       = " Not changed."
	settingsMainOnlyText = "Send /settings in the Main chat."
	settingsUsageText    = "Send /settings, /settings NAME or /settings NAME VALUE."
	badSettingsFileText  = "The settings file has a bad line, so tgc keeps the values in use. "
	cannotChangeText     = "Cannot change the settings: "
	tapTgcSetting        = 'n'
	tapValue             = 'v'
	tapCancel            = 'c'
)

var errNoSettingsFiles = errors.New("the settings files are not available")

type SettingsFiles interface {
	SettingsContent() (string, error)
	ChangeSetting(name, value string) (store.SettingLine, error)
}

type settingsMessage struct {
	receipt *bot.Receipt
	name    string
}

type settingsWait struct {
	key  string
	name string
}

type settingsState struct {
	inUse    store.Settings
	content  string
	messages map[string]*settingsMessage
	wait     *settingsWait
}

func newSettingsState(inUse store.Settings) settingsState {
	return settingsState{inUse: inUse, content: "", messages: map[string]*settingsMessage{}, wait: nil}
}

func (l *loop) mainTopic() topicKey {
	return topicKey{chatID: l.mainChat(), threadID: 0}
}

func tgcSettingText(err error) string {
	setting, isSetting := errors.AsType[store.SettingError](err)
	if isSetting {
		return setting.Detail
	}

	return cannotChangeText + err.Error()
}

func (l *loop) rememberSettings() {
	if l.options.SettingsFiles == nil {
		return
	}

	content, err := l.options.SettingsFiles.SettingsContent()
	if err == nil {
		l.settings.content = content
	}
}

func (l *loop) reloadSettings() {
	if l.options.SettingsFiles == nil {
		return
	}

	content, err := l.options.SettingsFiles.SettingsContent()
	if err != nil || content == l.settings.content {
		return
	}

	l.settings.content = content

	parsed, err := store.ReadSettings(content)
	if err != nil {
		l.sendNotice(l.mainTopic(), badSettingsFileText+tgcSettingText(err))

		return
	}

	l.settings.inUse = parsed
}

func (l *loop) changeTgcSetting(name, value string) (store.SettingLine, error) {
	if l.options.SettingsFiles == nil {
		return store.SettingLine{Name: "", Value: ""}, errNoSettingsFiles
	}

	line, err := l.options.SettingsFiles.ChangeSetting(name, value)
	if err != nil {
		return store.SettingLine{Name: "", Value: ""}, fmt.Errorf("change the setting: %w", err)
	}

	l.reloadSettings()

	return line, nil
}

func (l *loop) applyTgcSetting(name, value string) (string, bool) {
	line, err := l.changeTgcSetting(name, value)
	if err != nil {
		return tgcSettingText(err), false
	}

	return line.Name + ": " + line.Value + ".", true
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
		l.showTgcSettingValues(words[0])
	case settingsChangeWords:
		text, _ := l.applyTgcSetting(words[0], words[1])

		l.sendNotice(reply, text)
	default:
		l.sendNotice(reply, settingsUsageText)
	}

	return true
}

func (l *loop) inGroupChat(chatID int64) bool {
	return slices.Contains(l.groupChats(), chatID)
}

func (l *loop) showSettings() {
	lines := l.settings.inUse.Lines()
	texts := make([]string, 0, len(lines)+1)
	rows := make([][]bot.Button, 0, len(lines))
	key, _ := l.newButtonKey()

	texts = append(texts, settingsTitle)

	for index, line := range lines {
		texts = append(texts, line.Name+": "+line.Value)
		data := tgcSettingData(key, tapTgcSetting, index)
		rows = append(rows, []bot.Button{{Text: line.Name, Data: data}})
	}

	l.sendSettingsMessage(key, "", strings.Join(texts, "\n"), rows)
}

func tgcSettingData(key string, kind rune, index int) string {
	return settingsPrefix + key + ":" + string(kind) + strconv.Itoa(index)
}

func (l *loop) sendSettingsMessage(key, name, text string, rows [][]bot.Button) {
	main := l.mainTopic()

	receipt := l.sendOutgoing(bot.Outgoing{
		ChatID: main.chatID, ThreadID: main.threadID, Text: text,
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0, Rows: rows,
	})

	l.settings.messages[key] = &settingsMessage{receipt: receipt, name: name}
}

func (l *loop) valuesView(key string, choices store.SettingChoices) (string, [][]bot.Button) {
	current := l.settings.inUse.Value(choices.Name)
	buttons := make([]bot.Button, 0, len(choices.Common))

	for index, value := range choices.Common {
		label := value
		if value == current {
			label = checkMark + value
		}

		buttons = append(buttons, bot.Button{Text: label, Data: tgcSettingData(key, tapValue, index)})
	}

	rows := [][]bot.Button{buttons, {{Text: cancelButton, Data: tgcSettingData(key, tapCancel, 0)}}}

	return choices.Name + ": " + current + "\n" + choices.Hint, rows
}

func (l *loop) showTgcSettingValues(name string) {
	choices, err := store.ChoicesOf(name)
	if err != nil {
		l.sendNotice(l.mainTopic(), tgcSettingText(err))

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

	err := l.sends.Revise(message.receipt, bot.Revision{Text: text, Rows: rows})
	if err != nil {
		l.reportf("Cannot edit the settings message: %v", err)
	}
}

func (l *loop) endSettingsMessage(key, text string) {
	message, found := l.settings.messages[key]
	if !found {
		return
	}

	delete(l.settings.messages, key)

	l.reviseSettings(message, text, nil)
}

func (l *loop) endWaitOnForeignTap(callback bot.Callback) {
	wait := l.settings.wait
	if wait != nil && !strings.HasPrefix(callback.Data, settingsPrefix+wait.key+":") {
		l.settings.wait = nil
	}
}

func (l *loop) takeSettingsValue(message bot.Message, isCommand bool) bool {
	wait := l.settings.wait
	if wait == nil {
		return false
	}

	if isCommand || message.Text == "" {
		l.settings.wait = nil

		return false
	}

	text, changed := l.applyTgcSetting(wait.name, strings.TrimSpace(message.Text))
	if changed {
		l.settings.wait = nil

		l.endSettingsMessage(wait.key, text)
	}

	l.sendNotice(l.mainTopic(), text)

	return true
}

func (l *loop) tapSettings(ctx context.Context, callback bot.Callback) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, settingsPrefix), ":")

	message, found := l.settings.messages[fields[0]]
	if !found || len(fields) != settingsDataFields ||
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
	case kind == tapTgcSetting && message.name == "":
		l.tapTgcSettingName(fields[0], message, index)
	case kind == tapValue && message.name != "":
		l.tapTgcSettingValue(fields[0], message, index)
	case kind == tapCancel && message.name != "":
		l.settings.wait = nil

		current := l.settings.inUse.Value(message.name)

		l.endSettingsMessage(fields[0], message.name+": "+current+"."+notChangedText)
	}
}

func (l *loop) tapTgcSettingName(key string, message *settingsMessage, index int) {
	lines := l.settings.inUse.Lines()
	if index < 0 || index >= len(lines) {
		return
	}

	choices, err := store.ChoicesOf(lines[index].Name)
	if err != nil {
		return
	}

	message.name = choices.Name
	text, rows := l.valuesView(key, choices)

	l.reviseSettings(message, text, rows)

	l.settings.wait = &settingsWait{key: key, name: choices.Name}
}

func (l *loop) tapTgcSettingValue(key string, message *settingsMessage, index int) {
	choices, err := store.ChoicesOf(message.name)
	if err != nil || index < 0 || index >= len(choices.Common) {
		return
	}

	text, changed := l.applyTgcSetting(message.name, choices.Common[index])
	if !changed {
		l.sendNotice(l.mainTopic(), text)

		return
	}

	l.settings.wait = nil

	l.endSettingsMessage(key, text)
}
