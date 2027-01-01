package attached

import (
	"context"
	"crypto/rand"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	mcpSource     = "mcp"
	pluginSource  = "plugin"
	builtinSource = "builtin"
)

var errNoCommands = RefusalError{
	Text: "This session cannot take commands yet. " +
		"At the desk, type /reload-plugins or start the session again.",
}

type commandsRequest struct {
	Session  string          `json:"session"`
	Commands []listedCommand `json:"commands"`
}

type listedCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

func (l listedCommand) command() owned.Command {
	origin := owned.OriginOwner

	switch l.Source {
	case pluginSource, mcpSource:
		origin = owned.OriginPlugin
	case builtinSource:
		origin = owned.OriginAgent
	}

	return owned.Command{Name: l.Name, Description: l.Description, Origin: origin}
}

func runsAtDesk(name string) bool {
	switch name {
	case "code-review", "simplify", "security-review", "init", "doctor", "compact", "context",
		"reload-skills", "reload-plugins", "rename", "color", "plan", "clear", "dataviz",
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

func noSuchCommand(name string) RefusalError {
	return RefusalError{Text: "This session has no command /" + name + "."}
}

func (q *promptQueues) takeCommandsAndRefresh(sessionID string) ([]owned.Command, error) {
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
	sessionID, line string, beforeFresh func(), done func(CommandResult),
) (bool, error) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	current := q.lanes[sessionID]
	if current == nil || !current.present(time.Now(), q.timing) {
		return false, errNoAddOn
	}

	if !current.listed {
		return false, errNoCommands
	}

	command, args, found := findCommand(current.commands, line)
	if !found {
		name, _, _ := strings.Cut(line, " ")

		return false, noSuchCommand(name)
	}

	if !safeAtDesk(command, args) {
		return false, refusedAtDesk(command.Name)
	}

	fresh := command.StartsFresh()
	if fresh {
		beforeFresh()
	}

	q.enqueue(sessionID, current, &offeredPrompt{
		id: rand.Text()[:idLength], text: "", command: command.Name, args: args,
		done: func(result CommandResult) {
			result.Fresh = fresh
			if result.unknown {
				result.Refusal = noSuchCommand(command.Name).Text
			}

			done(result)
		},
		timer: nil, generation: 0, stale: false,
	})

	return fresh, nil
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

	moved, found := d.moved[key]

	return moved.sessionID, found
}

func (d *Driver) holdLane(key, sessionID string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	d.moved[key] = movedLane{sessionID: sessionID, pending: d.moved[key].pending + 1}
}

func (d *Driver) settleLane(key string, result CommandResult) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	moved := d.moved[key]
	moved.pending--

	if result.Entered && result.SessionID != "" {
		moved.sessionID = result.SessionID
	}

	if moved.pending == 0 && moved.sessionID == key {
		delete(d.moved, key)

		return
	}

	d.moved[key] = moved
}

func (d *Driver) keepLanes(pids []int) {
	keys := map[string]string{}

	for _, pid := range pids {
		if found, ok := d.read(pid); ok && owned.ProcessAlive(pid) {
			keys[found.SessionID] = found.key()
		}
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	maps.DeleteFunc(d.moved, func(key string, moved movedLane) bool {
		liveKey, running := keys[moved.sessionID]

		return moved.pending == 0 && (!running || liveKey == key)
	})
}

func (d *Driver) Commands(ctx context.Context, key string) ([]owned.Command, error) {
	sessionID, ok := d.laneID(ctx, key)
	if !ok {
		return nil, errSessionGone
	}

	commands, err := d.prompts.takeCommandsAndRefresh(sessionID)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(commands, func(command owned.Command) bool {
		return !safeAtDesk(command, "")
	}), nil
}

func (d *Driver) RunCommand(
	ctx context.Context, key, line string, done func(CommandResult),
) (bool, error) {
	sessionID, ok := d.laneID(ctx, key)
	if !ok {
		return false, errSessionGone
	}

	return d.prompts.offerCommand(
		sessionID, line, func() { d.holdLane(key, sessionID) },
		func(result CommandResult) {
			if result.Fresh {
				d.settleLane(key, result)
			}

			done(result)
		},
	)
}
