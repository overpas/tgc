package attached

import (
	"context"
	"crypto/rand"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	mcpSource    = "mcp"
	pluginSource = "plugin"
	builtinKind  = "builtin"
	clearName    = "clear"
)

var errNoCommands = RefusalError{
	Text: "This session cannot take commands yet. " +
		"At the desk, type /reload-plugins or start the session again.",
}

type commandsRequest struct {
	Session  string          `json:"session"`
	Commands []listedRequest `json:"commands"`
}

type listedRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

func (l listedRequest) command() owned.Command {
	origin := owned.OriginOwner

	switch l.Source {
	case pluginSource, mcpSource:
		origin = owned.OriginPlugin
	case builtinKind:
		origin = owned.OriginAgent
	}

	return owned.Command{Name: l.Name, Description: l.Description, Origin: origin}
}

func runsAtDesk(name string) bool {
	switch name {
	case "code-review", "simplify", "security-review", "init", "doctor", "compact", "context",
		"reload-skills", "reload-plugins", "rename", "color", "plan", clearName, "dataviz",
		"update-config", "verify", "debug", "batch", "claude-api", "run", "insights",
		"fewer-permission-prompts", "loop", "list-agents", "workflow-authoring",
		"run-skill-generator", "team-onboarding", "deep-research":
		return true
	}

	return false
}

func runsAtDeskWithArgs(name string) bool {
	return name == "effort" || name == "model"
}

func safeAtDesk(command owned.Command, args string) bool {
	return command.Origin != owned.OriginAgent || runsAtDesk(command.Name) ||
		runsAtDeskWithArgs(command.Name) && args != ""
}

func findCommand(commands []owned.Command, line string) (owned.Command, string, bool) {
	var (
		found   owned.Command
		args    string
		matched bool
	)

	for _, command := range commands {
		rest, matches := strings.CutPrefix(line, command.Name)
		if !matches || len(command.Name) <= len(found.Name) ||
			rest != "" && strings.TrimLeftFunc(rest, unicode.IsSpace) == rest {
			continue
		}

		found, args, matched = command, strings.TrimSpace(rest), true
	}

	return found, args, matched
}

func refusedAtDesk(name string) RefusalError {
	return RefusalError{
		Text: "/" + name + " works only at the desk, because it can open a window there.",
	}
}

func (q *promptQueues) catalog(sessionID string) ([]owned.Command, error) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	current := q.lanes[sessionID]
	if current == nil || !current.present(time.Now(), q.timing) {
		return nil, errNoAddOn
	}

	if !current.listed {
		return nil, errNoCommands
	}

	close(current.refresh)
	current.refresh = make(chan struct{})

	return slices.Clone(current.commands), nil
}

func (q *promptQueues) offerCommand(
	sessionID, line string, done func(CommandResult),
) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	current := q.lanes[sessionID]
	if current == nil || !current.present(time.Now(), q.timing) {
		return errNoAddOn
	}

	if !current.listed {
		return errNoCommands
	}

	command, args, found := findCommand(current.commands, line)
	if !found {
		name, _, _ := strings.Cut(line, " ")

		return RefusalError{Text: "This session has no command /" + name + "."}
	}

	if !safeAtDesk(command, args) {
		return refusedAtDesk(command.Name)
	}

	q.enqueue(sessionID, current, &offeredPrompt{
		id: rand.Text()[:idLength], text: "", command: command.Name, args: args, done: done,
		timer: nil, generation: 0, stale: false,
	})

	return nil
}

func (q *promptQueues) list(
	ctx, lifetime context.Context, sessionID string, commands []owned.Command,
) {
	deadline := time.NewTimer(q.timing.pollWait)
	defer deadline.Stop()

	q.mutex.Lock()
	q.prune(time.Now())

	current := q.laneOf(sessionID)
	current.commands, current.listed = commands, true
	current.listing++

	close(current.refresh)
	current.refresh = make(chan struct{})
	refresh := current.refresh

	q.mutex.Unlock()

	defer func() {
		q.mutex.Lock()
		defer q.mutex.Unlock()

		current.listing--
	}()

	select {
	case <-refresh:
	case <-deadline.C:
	case <-ctx.Done():
	case <-lifetime.Done():
	}
}

func (d *Driver) commandsHandler(lifetime context.Context) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body commandsRequest
		if !decodeLimited(writer, request, maxListBody, &body) || body.Session == "" {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		commands := make([]owned.Command, 0, len(body.Commands))
		for _, listed := range body.Commands {
			commands = append(commands, listed.command())
		}

		d.prompts.list(request.Context(), lifetime, body.Session, commands)
		writer.WriteHeader(http.StatusNoContent)
	})
}

func (d *Driver) laneID(ctx context.Context, key string) (string, bool) {
	sessionID, running := d.liveSessionID(ctx, key)
	if running {
		return sessionID, true
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	sessionID, moved := d.moved[key]

	return sessionID, moved
}

func (d *Driver) moveLane(key, sessionID string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	if sessionID == "" {
		delete(d.moved, key)
	} else {
		d.moved[key] = sessionID
	}
}

func (d *Driver) Commands(ctx context.Context, key string) ([]owned.Command, error) {
	sessionID, ok := d.laneID(ctx, key)
	if !ok {
		return nil, errSessionGone
	}

	commands, err := d.prompts.catalog(sessionID)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(commands, func(command owned.Command) bool {
		return !safeAtDesk(command, "")
	}), nil
}

func (d *Driver) RunCommand(
	ctx context.Context, key, line string, done func(CommandResult),
) error {
	sessionID, ok := d.laneID(ctx, key)
	if !ok {
		return errSessionGone
	}

	name, _, _ := strings.Cut(line, " ")
	if name != clearName {
		return d.prompts.offerCommand(sessionID, line, done)
	}

	d.moveLane(key, sessionID)

	err := d.prompts.offerCommand(sessionID, line, func(result CommandResult) {
		if result.Entered {
			d.moveLane(key, result.SessionID)
		} else {
			d.moveLane(key, "")
		}

		done(result)
	})
	if err != nil {
		d.moveLane(key, "")
	}

	return err
}

func (d *Driver) finishPrompt(body resultRequest) {
	d.prompts.finish(body.Session, body.ID, body.result())
}
