package attached

import (
	"bytes"
	"io"
	"maps"
	"os"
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

type labelsEntry struct {
	labels owned.SettingLabels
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

func hookLabels(
	payload wire.Node, current owned.SettingLabels,
) owned.SettingLabels {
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

func (d *Driver) labelsAfter(
	key, cwd, sessionID string, payload wire.Node,
) owned.SettingLabels {
	d.seedLabels(key, cwd, sessionID)

	d.mutex.Lock()
	defer d.mutex.Unlock()

	entry := d.labels[key]
	entry.labels = hookLabels(payload, entry.labels)
	d.labels[key] = entry

	return entry.labels
}

func (d *Driver) labelsOf(key string) owned.SettingLabels {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	return d.labels[key].labels
}

func (d *Driver) seedLabels(key, cwd, sessionID string) {
	d.mutex.Lock()
	seeded := d.labels[key].seeded
	d.mutex.Unlock()

	if seeded {
		return
	}

	started, found := d.conversationLabels(cwd, sessionID)
	if !found {
		return
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	entry := d.labels[key]
	entry.seeded = true

	if entry.labels.Model == "" {
		entry.labels.Model, entry.labels.Effort = started.Model, started.Effort
	}

	if entry.labels.Mode == "" {
		entry.labels.Mode = started.Mode
	}

	d.labels[key] = entry
}

func (d *Driver) forgetLabels(key string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	delete(d.labels, key)
}

func (d *Driver) keepLabels(pids []int) {
	var keys []string

	for _, pid := range pids {
		if found, ok := d.read(pid); ok && owned.ProcessAlive(pid) {
			keys = append(keys, found.key())
		}
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()

	maps.DeleteFunc(d.labels, func(key string, _ labelsEntry) bool {
		return !slices.Contains(keys, key)
	})
}

func (d *Driver) conversationLabels(cwd, sessionID string) (owned.SettingLabels, bool) {
	none := owned.SettingLabels{Model: "", Effort: "", Mode: ""}

	folder, found := d.conversationFile(cwd, sessionID)
	if !found {
		return none, false
	}

	tail, ok := tailOf(folder, sessionID+conversationExt)
	if !ok {
		return none, false
	}

	return recordedLabels(tail), true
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

func recordedLabels(tail []byte) owned.SettingLabels {
	labels := owned.SettingLabels{Model: "", Effort: "", Mode: ""}

	for line := range bytes.Lines(tail) {
		record, err := wire.Parse(line)
		if err != nil || record.Key("isSidechain").Bool() {
			continue
		}

		switch record.Key("type").Text() {
		case recordAssistant:
			model := record.Path("message", keyModel).Text()
			if model != "" && model != syntheticModel {
				labels.Model, labels.Effort = modelName(model), record.Key("effort").Text()
			}
		case recordMode, recordUser:
			if mode := record.Key(keyPermissionMode).Text(); mode != "" {
				labels.Mode = owned.ModeLabel(mode)
			}
		}
	}

	return labels
}
