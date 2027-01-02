package reconcile

import (
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
)

func (c *commandListing) matches(listed []listedCommand) []listedCommand {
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

func (c *commandListing) selection(listed []listedCommand) []listedCommand {
	if c.query != "" {
		return c.matches(listed)
	}

	return inGroup(listed, c.group)
}

func pageCount(commands int) int {
	return max((commands+commandPageSize-1)/commandPageSize, 1)
}

func (c *commandListing) settle(listed []listedCommand) {
	if c.query == "" && len(inGroup(listed, c.group)) == 0 {
		groups := commandGroups()
		c.group = groups[slices.IndexFunc(groups, func(group commandGroup) bool {
			return len(inGroup(listed, group)) > 0
		})]
	}

	selected := c.selection(listed)
	c.page = min(max(c.page, 0), pageCount(len(selected))-1)
	c.onPage = selected[c.page*commandPageSize : min((c.page+1)*commandPageSize, len(selected))]
}

func (c *commandListing) button(text, action string) bot.Button {
	return bot.Button{Text: text, Data: commandsPrefix + c.key + ":" + action}
}

func (c *commandListing) render(listed []listedCommand) (string, [][]bot.Button) {
	var rows [][]bot.Button

	count := len(c.selection(listed))
	pages := pageCount(count)
	title := c.group.title()

	if c.query != "" {
		title = matchTitle(count, c.query)
	}

	if pages > 1 {
		title += ", page " + strconv.Itoa(c.page+1) + " of " + strconv.Itoa(pages)
	}

	if c.query == "" {
		title += "\n" + searchHint
		rows = c.groupRows(listed)
	}

	for index, command := range c.onPage {
		label := command.label
		if c.query != "" {
			label = command.group.mark() + separator + label
		}

		rows = append(rows, []bot.Button{
			c.button(truncate(label, commandButtonCut), actionCommand+strconv.Itoa(index)),
		})
	}

	var turns []bot.Button

	if c.page > 0 {
		turns = append(turns, c.button(backButton, actionPage+strconv.Itoa(c.page-1)))
	}

	if c.page < pages-1 {
		turns = append(turns, c.button(nextPageButton, actionPage+strconv.Itoa(c.page+1)))
	}

	if len(turns) > 0 {
		rows = append(rows, turns)
	}

	return title, rows
}

func (c *commandListing) groupRows(listed []listedCommand) [][]bot.Button {
	var buttons []bot.Button

	for _, group := range commandGroups() {
		count := len(inGroup(listed, group))
		if count == 0 {
			continue
		}

		label := group.title() + " " + strconv.Itoa(count)
		if group == c.group {
			label = checkMark + label
		}

		buttons = append(buttons, c.button(label, actionGroup+strconv.Itoa(int(group))))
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
	text := "`" + command.label + "`"

	description := truncate(command.description, commandDescriptionCut)
	if description != "" {
		text += "\n\n" + bot.EscapeMarkdown(description)
	}

	return text
}
