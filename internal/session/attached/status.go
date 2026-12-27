package attached

import (
	"bytes"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/wire"
)

const (
	conversationTail  = 512 * 1024
	syntheticModel    = "<synthetic>"
	recordAssistant   = "assistant"
	recordUser        = "user"
	recordMode        = "permission-mode"
	keyModel          = "model"
	keyPermissionMode = "permissionMode"
)

var modelID = regexp.MustCompile(
	`^claude-([a-z]+)-(\d{1,2})(?:-(\d{1,2}))?(?:-\d{8})?(?:\[[^\]]*\])?$`,
)

type statusEntry struct {
	status owned.Status
	seeded bool
}

func modelName(id string) string {
	parts := modelID.FindStringSubmatch(id)
	if parts == nil {
		return id
	}

	family, major, minor := parts[1], parts[2], parts[3]

	name := strings.ToUpper(family[:1]) + family[1:] + " " + major
	if minor != "" {
		name += "." + minor
	}

	return name
}

func hookStatus(payload wire.Node, current owned.Status) owned.Status {
	if payload.Key("agent_id").Text() != "" {
		return current
	}

	if model := payload.Key(keyModel).Text(); model != "" {
		current.Model = modelName(model)
		current.Effort = payload.Path("effort", "level").Text()
	}

	if mode := payload.Key("permission_mode").Text(); mode != "" {
		current.Mode = owned.ModeLabel(mode)
	}

	return current
}

func (d *Driver) statusAfter(key, cwd, sessionID string, payload wire.Node) *owned.Status {
	d.seedStatus(key, cwd, sessionID)

	d.mutex.Lock()
	defer d.mutex.Unlock()

	entry := d.statuses[key]
	entry.status = hookStatus(payload, entry.status)
	d.statuses[key] = entry

	return known(entry.status)
}

func known(status owned.Status) *owned.Status {
	if status == (owned.Status{Model: "", Effort: "", Mode: ""}) {
		return nil
	}

	return &status
}

func (d *Driver) statusOf(key string) *owned.Status {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	return known(d.statuses[key].status)
}

func (d *Driver) seedStatus(key, cwd, sessionID string) {
	d.mutex.Lock()
	seeded := d.statuses[key].seeded
	d.mutex.Unlock()

	if seeded {
		return
	}

	started, found := d.conversationStatus(cwd, sessionID)
	if !found {
		return
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	entry := d.statuses[key]
	entry.seeded = true

	if entry.status.Model == "" {
		entry.status.Model, entry.status.Effort = started.Model, started.Effort
	}

	if entry.status.Mode == "" {
		entry.status.Mode = started.Mode
	}

	d.statuses[key] = entry
}

func (d *Driver) forgetEnded(key string, keepsTopic bool) {
	if keepsTopic {
		return
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	delete(d.statuses, key)
}

func (d *Driver) keepStatuses(pids []int) {
	var keys []string

	for _, pid := range pids {
		if found, ok := d.read(pid); ok && owned.ProcessAlive(pid) {
			keys = append(keys, found.key())
		}
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	maps.DeleteFunc(d.statuses, func(key string, _ statusEntry) bool {
		return !slices.Contains(keys, key)
	})
}

func (d *Driver) conversationStatus(cwd, sessionID string) (owned.Status, bool) {
	root := filepath.Join(d.home, projectsDir)

	for _, name := range conversationFolders(root, cwd) {
		tail, ok := tailOf(filepath.Join(root, name), sessionID+conversationExt)
		if ok {
			return recordedStatus(tail), true
		}
	}

	return owned.Status{Model: "", Effort: "", Mode: ""}, false
}

func tailOf(folder, name string) ([]byte, bool) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, false
	}

	defer func() { _ = root.Close() }()

	file, err := root.Open(name)
	if err != nil {
		return nil, false
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, false
	}

	start := max(info.Size()-conversationTail, 0)

	data, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
	if err != nil {
		return nil, false
	}

	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}

	return data, true
}

func recordedStatus(tail []byte) owned.Status {
	status := owned.Status{Model: "", Effort: "", Mode: ""}

	for line := range bytes.Lines(tail) {
		record, err := wire.Parse(line)
		if err != nil || record.Key("isSidechain").Bool() {
			continue
		}

		switch record.Key("type").Text() {
		case recordAssistant:
			model := record.Path("message", keyModel).Text()
			if model != "" && model != syntheticModel {
				status.Model, status.Effort = modelName(model), record.Key("effort").Text()
			}
		case recordMode, recordUser:
			if mode := record.Key(keyPermissionMode).Text(); mode != "" {
				status.Mode = owned.ModeLabel(mode)
			}
		}
	}

	return status
}
