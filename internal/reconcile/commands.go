package reconcile

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	commandCommands        = "commands"
	commandsPrefix         = "c:"
	commandsDescription    = "Show the skills and commands of this session"
	commandsNeedRunning    = "The list needs a running session. Write a message here to continue it."
	commandsUnreadableText = "The list of this session cannot be read now."
	commandGoneText        = "This session no longer has this command."
	searchHint             = "To search, send /commands and a word."
	commandPageSize        = 8
	commandGroupsInRow     = 2
	commandMenusKept       = 32
	commandDescriptionCut  = 500
	commandButtonCut       = 60
	commandDataFields      = 2
	previousPageButton     = "‹ Back"
	nextPageButton         = "Next ›"
	runButton              = "Run"
)

type commandGroup int

const (
	groupSkills commandGroup = iota
	groupPlugins
	groupClaude
	groupTgc
	commandGroupCount
)

func (g commandGroup) title() string {
	switch g {
	case groupSkills:
		return "Skills"
	case groupPlugins:
		return "Plugins"
	case groupClaude:
		return "Claude"
	case groupTgc, commandGroupCount:
	}

	return "tgc"
}

func (g commandGroup) mark() string {
	switch g {
	case groupSkills:
		return "Skill"
	case groupPlugins:
		return "Plugin"
	case groupClaude, groupTgc, commandGroupCount:
	}

	return g.title()
}

type listedCommand struct {
	group       commandGroup
	name        string
	shown       string
	description string
}

type menuOwner struct {
	live *liveSession
	desk *deskSession
}

type commandMenu struct {
	key     string
	topic   topicKey
	owner   menuOwner
	receipt *bot.Receipt
	query   string
	group   commandGroup
	page    int
	shown   []listedCommand
	card    *listedCommand
	ran     bool
}

func isTgcName(name string) bool {
	return name == commandSettings || slices.ContainsFunc(groupCommands(), func(entry [2]string) bool {
		return entry[0] == name
	})
}

func worksAtDesk(name string) bool {
	return name == commandStatus || name == commandCommands ||
		name == commandNew || name == commandList
}

func listedCommands(commands []owned.Command, desk bool) []listedCommand {
	listed := make([]listedCommand, 0, len(commands))

	for _, command := range commands {
		group := groupSkills

		switch command.Origin {
		case owned.OriginOwner:
		case owned.OriginPlugin:
			group = groupPlugins
		case owned.OriginAgent:
			group = groupClaude
		}

		shown := "/" + command.Name

		if isTgcName(strings.ToLower(command.Name)) {
			if group == groupClaude {
				continue
			}

			shown = "/" + shown
		}

		listed = append(listed, listedCommand{
			group: group, name: command.Name, shown: shown, description: command.Description,
		})
	}

	for _, entry := range groupCommands() {
		if !desk || worksAtDesk(entry[0]) {
			listed = append(listed, listedCommand{
				group: groupTgc, name: entry[0], shown: "/" + entry[0], description: entry[1],
			})
		}
	}

	return listed
}

func findListed(listed []listedCommand, wanted listedCommand) (listedCommand, bool) {
	index := slices.IndexFunc(listed, func(candidate listedCommand) bool {
		return candidate.group == wanted.group && candidate.name == wanted.name
	})
	if index < 0 {
		var none listedCommand

		return none, false
	}

	return listed[index], true
}

func (c *commandMenu) matches(listed []listedCommand) []listedCommand {
	query := strings.ToLower(c.query)

	return slices.DeleteFunc(slices.Clone(listed), func(command listedCommand) bool {
		return !strings.Contains(strings.ToLower(command.name), query) &&
			!strings.Contains(strings.ToLower(command.description), query)
	})
}

func inGroup(listed []listedCommand, group commandGroup) []listedCommand {
	return slices.DeleteFunc(slices.Clone(listed), func(command listedCommand) bool {
		return command.group != group
	})
}

func (c *commandMenu) button(text, action string) bot.Button {
	return bot.Button{Text: text, Data: commandsPrefix + c.key + ":" + action}
}

func (c *commandMenu) render(listed []listedCommand) (string, [][]bot.Button) {
	var (
		title  string
		rows   [][]bot.Button
		shown  []listedCommand
		prefix bool
	)

	if c.query != "" {
		shown = c.matches(listed)
		prefix = true
		title = matchTitle(len(shown), c.query)
	} else {
		if len(inGroup(listed, c.group)) == 0 {
			c.group = listed[0].group
		}

		shown = inGroup(listed, c.group)
		title = c.group.title()
	}

	pages := max((len(shown)+commandPageSize-1)/commandPageSize, 1)
	c.page = min(max(c.page, 0), pages-1)

	if pages > 1 {
		title += ", page " + strconv.Itoa(c.page+1) + " of " + strconv.Itoa(pages)
	}

	if c.query == "" {
		title += "\n" + searchHint
		rows = c.groupRows(listed)
	}

	c.shown = shown[c.page*commandPageSize : min((c.page+1)*commandPageSize, len(shown))]

	for index, command := range c.shown {
		label := command.shown
		if prefix {
			label = command.group.mark() + separator + label
		}

		rows = append(rows, []bot.Button{
			c.button(truncate(label, commandButtonCut), "t"+strconv.Itoa(index)),
		})
	}

	var turns []bot.Button

	if c.page > 0 {
		turns = append(turns, c.button(previousPageButton, "p"+strconv.Itoa(c.page-1)))
	}

	if c.page < pages-1 {
		turns = append(turns, c.button(nextPageButton, "p"+strconv.Itoa(c.page+1)))
	}

	if len(turns) > 0 {
		rows = append(rows, turns)
	}

	return title, rows
}

func (c *commandMenu) groupRows(listed []listedCommand) [][]bot.Button {
	var buttons []bot.Button

	for group := range commandGroupCount {
		count := len(inGroup(listed, group))
		if count == 0 {
			continue
		}

		label := group.title() + " " + strconv.Itoa(count)
		if group == c.group {
			label = checkMark + label
		}

		buttons = append(buttons, c.button(label, "g"+strconv.Itoa(int(group))))
	}

	return slices.Collect(slices.Chunk(buttons, commandGroupsInRow))
}

func matchTitle(count int, query string) string {
	noun := " commands match \""
	if count == 1 {
		noun = " command matches \""
	}

	return strconv.Itoa(count) + noun + query + "\"."
}

func cardText(command listedCommand) string {
	text := "`" + command.shown + "`"

	description := truncate(command.description, commandDescriptionCut)
	if description != "" {
		text += "\n\n" + bot.EscapeMarkdown(description)
	}

	return text
}

func (l *loop) menuOwnerOf(topic topicKey) menuOwner {
	if live := l.live[topic]; live != nil {
		return menuOwner{live: live, desk: nil}
	}

	for _, desk := range l.desks.sessions {
		if desk.topic == topic {
			return menuOwner{live: nil, desk: desk}
		}
	}

	return menuOwner{live: nil, desk: nil}
}

func (l *loop) commandsOf(ctx context.Context, owner menuOwner) ([]listedCommand, string) {
	switch {
	case owner.live != nil:
		commands := owner.live.session.Commands()
		if len(commands) == 0 {
			return nil, commandsUnreadableText
		}

		return listedCommands(commands, false), ""
	case owner.desk == nil:
		return nil, commandsNeedRunning
	case l.options.DeskCommands == nil:
		return nil, deskCommandText
	}

	commands, err := l.options.DeskCommands.Commands(ctx, owner.desk.key)
	if err != nil {
		refusal := runFailureText(err)
		if refusal == deskNotReachedText {
			refusal = commandsUnreadableText
		}

		return nil, refusal
	}

	return listedCommands(commands, true), ""
}

func (l *loop) showCommands(ctx context.Context, topic topicKey, query string) {
	owner := l.menuOwnerOf(topic)

	listed, problem := l.commandsOf(ctx, owner)
	if problem != "" {
		l.sendNotice(topic, problem)

		return
	}

	key, _ := l.newButtonKey()
	list := &commandMenu{
		key: key, topic: topic, owner: owner, receipt: nil, query: query,
		group: groupSkills, page: 0, shown: nil, card: nil, ran: false,
	}

	if query != "" && len(list.matches(listed)) == 0 {
		l.sendNotice(topic, "No command matches \""+query+"\".")

		return
	}

	text, rows := list.render(listed)

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: topic.chatID, ThreadID: topic.threadID, Text: text,
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send the command list: %v", err)

		return
	}

	list.receipt = receipt

	l.commandMenus = append(l.commandMenus, list)
	if len(l.commandMenus) > commandMenusKept {
		l.commandMenus = slices.Delete(l.commandMenus, 0, 1)
	}
}

func (l *loop) dropCommandMenus(owner menuOwner) {
	l.commandMenus = slices.DeleteFunc(l.commandMenus, func(list *commandMenu) bool {
		return list.owner == owner
	})
}

func (l *loop) reviseList(list *commandMenu, revision bot.Revision) {
	err := l.sends.Revise(list.receipt, revision)
	if err != nil {
		l.reportf("Cannot edit the command list: %v", err)
	}
}

func (l *loop) tappedList(callback bot.Callback) (*commandMenu, string) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, commandsPrefix), ":")
	if len(fields) != commandDataFields || fields[1] == "" {
		return nil, ""
	}

	index := slices.IndexFunc(l.commandMenus, func(list *commandMenu) bool {
		return list.key == fields[0] && list.topic.chatID == callback.ChatID
	})
	if index < 0 {
		return nil, ""
	}

	return l.commandMenus[index], fields[1]
}

func (l *loop) tapCommands(ctx context.Context, callback bot.Callback) {
	list, action := l.tappedList(callback)

	switch {
	case list == nil || l.menuOwnerOf(list.topic) != list.owner:
		l.answer(ctx, callback.ID, pickerGoneText)

		return
	case list.ran:
		l.answer(ctx, callback.ID, choiceClosedText)

		return
	}

	listed, problem := l.commandsOf(ctx, list.owner)
	if problem != "" {
		l.answer(ctx, callback.ID, problem)

		return
	}

	verb, number := action[:1], 0
	if len(action) > 1 {
		parsed, err := strconv.Atoi(action[1:])
		if err != nil || parsed < 0 {
			l.answer(ctx, callback.ID, "")

			return
		}

		number = parsed
	}

	switch verb {
	case "g":
		list.card, list.group, list.page = nil, commandGroup(number), 0
	case "p":
		list.card, list.page = nil, number
	case "b":
		list.card = nil
	case "t":
		if number >= len(list.shown) {
			l.answer(ctx, callback.ID, "")

			return
		}

		l.openCard(ctx, callback, list, listed, list.shown[number])

		return
	case "r":
		l.runCard(ctx, callback, list, listed)

		return
	}

	l.answer(ctx, callback.ID, "")

	text, rows := list.render(listed)
	l.reviseList(list, bot.Revision{Text: text, Rows: rows, Format: bot.FormatPlain})
}

func (l *loop) openCard(
	ctx context.Context, callback bot.Callback, list *commandMenu,
	listed []listedCommand, wanted listedCommand,
) {
	command, found := findListed(listed, wanted)
	if !found {
		l.answer(ctx, callback.ID, commandGoneText)

		return
	}

	l.answer(ctx, callback.ID, "")

	list.card = &command

	l.reviseList(list, bot.Revision{
		Text: cardText(command), Format: bot.FormatMarkdown,
		Rows: [][]bot.Button{{list.button(runButton, "r"), list.button(previousPageButton, "b")}},
	})
}

func (l *loop) runCard(
	ctx context.Context, callback bot.Callback, list *commandMenu, listed []listedCommand,
) {
	if list.card == nil {
		l.answer(ctx, callback.ID, "")

		return
	}

	command, found := findListed(listed, *list.card)
	if !found {
		l.answer(ctx, callback.ID, commandGoneText)

		return
	}

	l.answer(ctx, callback.ID, "")

	list.ran = true

	l.reviseList(list, bot.Revision{Text: command.shown, Rows: nil, Format: bot.FormatPlain})
	l.runListed(ctx, list, callback.MessageID, command)
}

func (l *loop) runListed(
	ctx context.Context, list *commandMenu, messageID int64, command listedCommand,
) {
	if command.group == groupTgc {
		l.routeMessage(ctx, bot.Message{
			ID: messageID, ChatID: list.topic.chatID, ThreadID: list.topic.threadID,
			Text: "/" + command.name, Caption: "", AlbumID: "", Attachments: nil,
			TopicMessage: false, TopicName: "",
		})

		return
	}

	if list.owner.live != nil {
		l.prompt(list.owner.live, messageID, plainPrompt("/"+command.name))

		return
	}

	l.runDeskCommand(ctx, list.owner.desk, messageID, command.name)
}
