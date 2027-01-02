package owned

import (
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/wire"
)

const (
	internalCommandPrefix  = "__"
	internalWorkflowLaunch = "workflow-launch-exec"
	freshCommand           = "clear"
)

type CommandOrigin int

const (
	OriginOwner CommandOrigin = iota
	OriginPlugin
	OriginAgent
)

type Command struct {
	Name        string
	Description string
	Origin      CommandOrigin
}

func (c Command) StartsFresh() bool {
	return c.Origin == OriginAgent && c.Name == freshCommand
}

func (s *Session) Commands() []Command {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return slices.Clone(s.commands)
}

func (s *Session) setCommands(list wire.Node) {
	commands := parseCommands(list)

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.commands = commands
}

func parseCommands(list wire.Node) []Command {
	items := list.List()
	commands := make([]Command, 0, len(items))

	for _, item := range items {
		name := item.Key(keyName).Text()
		if name == "" || name == internalWorkflowLaunch ||
			strings.HasPrefix(name, internalCommandPrefix) {
			continue
		}

		description := item.Key("menuDescription").Text()
		if description == "" {
			description = item.Key(keyDescription).Text()
		}

		description = strings.TrimSuffix(description, item.Key("descriptionEnding").Text())

		commands = append(commands, Command{
			Name: name, Description: description, Origin: originOf(item),
		})
	}

	return commands
}

func originOf(item wire.Node) CommandOrigin {
	switch {
	case item.Key("builtin").Bool():
		return OriginAgent
	case item.Key("source").Text() != "":
		return OriginOwner
	}

	return OriginPlugin
}
