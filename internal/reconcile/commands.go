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
	commandListingsKept    = 32
	commandDescriptionCut  = 500
	commandButtonCut       = 60
	commandDataFields      = 2
	backButton             = "‹ Back"
	nextPageButton         = "Next ›"
	runButton              = "Run"
	actionGroup            = "g"
	actionPage             = "p"
	actionBack             = "b"
	actionCommand          = "t"
	actionRun              = "r"
)

type commandGroup int

const (
	groupSkills commandGroup = iota
	groupPlugins
	groupClaude
	groupTgc
)

func commandGroups() []commandGroup {
	return []commandGroup{groupSkills, groupPlugins, groupClaude, groupTgc}
}

func (g commandGroup) title() string {
	switch g {
	case groupSkills:
		return "Skills"
	case groupPlugins:
		return "Plugins"
	case groupClaude:
		return "Claude"
	case groupTgc:
	}

	return "tgc"
}

func (g commandGroup) mark() string {
	switch g {
	case groupSkills:
		return "Skill"
	case groupPlugins:
		return "Plugin"
	case groupClaude, groupTgc:
	}

	return g.title()
}

type listedCommand struct {
	group       commandGroup
	name        string
	label       string
	description string
}

type commandListing struct {
	key     string
	topic   topicKey
	owner   sessionOwner
	receipt *bot.Receipt
	query   string
	group   commandGroup
	page    int
	onPage  []listedCommand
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

		label := "/" + command.Name

		if isTgcName(strings.ToLower(command.Name)) {
			if group == groupClaude {
				continue
			}

			label = "/" + label
		}

		listed = append(listed, listedCommand{
			group: group, name: command.Name, label: label, description: command.Description,
		})
	}

	for _, entry := range groupCommands() {
		if !desk || worksAtDesk(entry[0]) {
			listed = append(listed, listedCommand{
				group: groupTgc, name: entry[0], label: "/" + entry[0], description: entry[1],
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

func (l *loop) deskAt(topic topicKey) *deskSession {
	for _, desk := range l.desks.sessions {
		if desk.topic == topic {
			return desk
		}
	}

	return nil
}

func (l *loop) stillRuns(list *commandListing) bool {
	switch session := list.owner.(type) {
	case *liveSession:
		return l.live[list.topic] == session
	case *deskSession:
		return l.live[list.topic] == nil && l.deskAt(list.topic) == session
	}

	return false
}

func (l *loop) commandsOf(ctx context.Context, owner sessionOwner) ([]listedCommand, string) {
	switch session := owner.(type) {
	case *liveSession:
		commands := session.session.Commands()
		if len(commands) == 0 {
			return nil, commandsUnreadableText
		}

		return listedCommands(commands, false), ""
	case *deskSession:
		if l.options.DeskCommands == nil {
			return nil, deskCommandText
		}

		commands, err := l.options.DeskCommands.Commands(ctx, session.key)
		if err != nil {
			refusal := runFailureText(err)
			if refusal == deskNotReachedText {
				refusal = commandsUnreadableText
			}

			return nil, refusal
		}

		return listedCommands(commands, true), ""
	}

	return nil, commandsNeedRunning
}

func (l *loop) showCommands(ctx context.Context, topic topicKey, query string) {
	var owner sessionOwner

	if live := l.live[topic]; live != nil {
		owner = live
	} else if desk := l.deskAt(topic); desk != nil {
		owner = desk
	}

	listed, problem := l.commandsOf(ctx, owner)
	if problem != "" {
		l.sendNotice(topic, problem)

		return
	}

	key, _ := l.newButtonKey()
	list := &commandListing{
		key: key, topic: topic, owner: owner, receipt: nil, query: query,
		group: groupSkills, page: 0, onPage: nil, card: nil, ran: false,
	}

	if query != "" && len(list.matches(listed)) == 0 {
		l.sendNotice(topic, "No command matches \""+query+"\".")

		return
	}

	list.settle(listed)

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

	l.commandListings = append(l.commandListings, list)
	if len(l.commandListings) > commandListingsKept {
		l.commandListings = slices.Delete(l.commandListings, 0, 1)
	}
}

func (l *loop) dropCommandListings(owner sessionOwner) {
	l.commandListings = slices.DeleteFunc(l.commandListings, func(list *commandListing) bool {
		return list.owner == owner
	})
}

func (l *loop) reviseList(list *commandListing, revision bot.Revision) {
	err := l.sends.Revise(list.receipt, revision)
	if err != nil {
		l.reportf("Cannot edit the command list: %v", err)
	}
}

func (l *loop) tappedList(callback bot.Callback) (*commandListing, string) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, commandsPrefix), ":")
	if len(fields) != commandDataFields || fields[1] == "" {
		return nil, ""
	}

	index := slices.IndexFunc(l.commandListings, func(list *commandListing) bool {
		return list.key == fields[0] && list.topic.chatID == callback.ChatID
	})
	if index < 0 {
		return nil, ""
	}

	return l.commandListings[index], fields[1]
}

func (c *commandListing) splitAction(action string) (string, int, bool) {
	verb, digits := action[:1], action[1:]

	number := 0

	if digits != "" {
		parsed, err := strconv.Atoi(digits)
		if err != nil || parsed < 0 {
			return verb, 0, false
		}

		number = parsed
	}

	switch verb {
	case actionGroup:
		return verb, number, slices.Contains(commandGroups(), commandGroup(number))
	case actionCommand:
		return verb, number, number < len(c.onPage)
	}

	return verb, number, true
}

func (l *loop) tapCommands(ctx context.Context, callback bot.Callback) {
	list, action := l.tappedList(callback)

	switch {
	case list == nil || !l.stillRuns(list):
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

	verb, number, valid := list.splitAction(action)
	if !valid {
		l.answer(ctx, callback.ID, "")

		return
	}

	switch verb {
	case actionGroup:
		list.card, list.group, list.page = nil, commandGroup(number), 0
	case actionPage:
		list.card, list.page = nil, number
	case actionBack:
		list.card = nil
	case actionCommand:
		l.openCard(ctx, callback, list, listed, list.onPage[number])

		return
	case actionRun:
		l.runCard(ctx, callback, list, listed)

		return
	}

	l.answer(ctx, callback.ID, "")

	list.settle(listed)

	text, rows := list.render(listed)
	l.reviseList(list, bot.Revision{Text: text, Rows: rows, Format: bot.FormatPlain})
}

func (l *loop) openCard(
	ctx context.Context, callback bot.Callback, list *commandListing,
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
		Rows: [][]bot.Button{{list.button(runButton, actionRun), list.button(backButton, actionBack)}},
	})
}

func (l *loop) runCard(
	ctx context.Context, callback bot.Callback, list *commandListing, listed []listedCommand,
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

	l.reviseList(list, bot.Revision{Text: command.label, Rows: nil, Format: bot.FormatPlain})
	l.runListed(ctx, list, callback.MessageID, command)
}

func (l *loop) runListed(
	ctx context.Context, list *commandListing, messageID int64, command listedCommand,
) {
	if command.group == groupTgc {
		l.routeMessage(ctx, bot.Message{
			ID: messageID, ChatID: list.topic.chatID, ThreadID: list.topic.threadID,
			Text: "/" + command.name, Caption: "", AlbumID: "", Attachments: nil,
			TopicMessage: false, TopicName: "",
		})

		return
	}

	switch session := list.owner.(type) {
	case *liveSession:
		l.prompt(session, messageID, plainPrompt("/"+command.name))
	case *deskSession:
		l.runDeskCommand(ctx, session, messageID, command.name)
	}
}
