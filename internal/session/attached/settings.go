package attached

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	settingsFile = ".claude/settings.json"
	hookVerb     = "hook"
	hookProgram  = "tgc"
	hookTimeout  = 10
	newFileMode  = 0o600
	dirMode      = 0o700
	hooksKey     = "hooks"
	commandKey   = "command"
)

func neededEvents() []string {
	return []string{
		hookPrompt, hookToolUse, hookDisplay, hookStop, hookEnd, hookNotify, hookPermission,
	}
}

func Command(program string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(program)

	return `"` + escaped + `" ` + hookVerb
}

func isOwnCommand(command string) bool {
	rest, found := strings.CutSuffix(strings.TrimSpace(command), " "+hookVerb)
	if !found {
		return false
	}

	program := strings.TrimSpace(rest)
	if quoted, isQuoted := strings.CutPrefix(program, `"`); isQuoted {
		program = strings.TrimSuffix(quoted, `"`)
		program = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, "$", "\\`", "`").Replace(program)
	}

	return filepath.Base(program) == hookProgram
}

type document map[string]any

func settingsPath(home string) string {
	path := filepath.Join(home, settingsFile)

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}

	return resolved
}

func load(home string) (document, os.FileMode, bool, error) {
	path := settingsPath(home)

	root, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return document{}, newFileMode, false, nil
	}

	if err != nil {
		return nil, 0, false, fmt.Errorf("read the Claude Code settings: %w", err)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(filepath.Base(path))
	if errors.Is(err, os.ErrNotExist) {
		return document{}, newFileMode, false, nil
	}

	if err != nil {
		return nil, 0, false, fmt.Errorf("read the Claude Code settings: %w", err)
	}

	info, err := root.Stat(filepath.Base(path))
	if err != nil {
		return nil, 0, false, fmt.Errorf("read the Claude Code settings: %w", err)
	}

	doc := document{}

	if len(bytes.TrimSpace(data)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()

		err = decoder.Decode(&doc)
		if err != nil {
			return nil, 0, false, fmt.Errorf("parse the Claude Code settings: %w", err)
		}
	}

	return doc, info.Mode().Perm(), true, nil
}

func save(home string, doc document, mode os.FileMode) error {
	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")

	err := encoder.Encode(doc)
	if err != nil {
		return fmt.Errorf("encode the Claude Code settings: %w", err)
	}

	path := settingsPath(home)

	err = os.MkdirAll(filepath.Dir(path), dirMode)
	if err != nil {
		return fmt.Errorf("make the Claude Code folder: %w", err)
	}

	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("make a temporary file: %w", err)
	}

	_, err = temp.Write(out.Bytes())
	if err == nil {
		err = temp.Chmod(mode)
	}

	if err == nil {
		err = temp.Sync()
	}

	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}

	if err == nil {
		err = os.Rename(temp.Name(), path)
	}

	if err != nil {
		_ = os.Remove(temp.Name())

		return fmt.Errorf("write the Claude Code settings: %w", err)
	}

	return nil
}

func groupsOf(doc document, event string) []any {
	hooks, _ := doc[hooksKey].(map[string]any)
	groups, _ := hooks[event].([]any)

	return groups
}

func ownEntries(group any) ([]any, int) {
	object, _ := group.(map[string]any)
	list, _ := object[hooksKey].([]any)
	own := 0

	for _, entry := range list {
		hook, _ := entry.(map[string]any)
		command, _ := hook[commandKey].(string)

		if isOwnCommand(command) {
			own++
		}
	}

	return list, own
}

func dropOwn(groups []any) ([]any, int) {
	kept := make([]any, 0, len(groups))
	removed := 0

	for _, group := range groups {
		object, isObject := group.(map[string]any)
		if !isObject {
			kept = append(kept, group)

			continue
		}

		list, own := ownEntries(group)
		if own == 0 {
			kept = append(kept, group)

			continue
		}

		removed += own

		rest := slices.DeleteFunc(slices.Clone(list), func(entry any) bool {
			hook, _ := entry.(map[string]any)
			command, _ := hook[commandKey].(string)

			return isOwnCommand(command)
		})
		if len(rest) == 0 {
			continue
		}

		changed := maps.Clone(object)
		changed[hooksKey] = rest
		kept = append(kept, changed)
	}

	return kept, removed
}

func removeOwn(doc document) int {
	hooks, _ := doc[hooksKey].(map[string]any)
	removed := 0

	for event, value := range hooks {
		groups, _ := value.([]any)

		kept, count := dropOwn(groups)
		removed += count

		switch {
		case count == 0:
		case len(kept) == 0:
			delete(hooks, event)
		default:
			hooks[event] = kept
		}
	}

	if removed > 0 && len(hooks) == 0 {
		delete(doc, hooksKey)
	}

	return removed
}

func Install(home, program string) error {
	doc, mode, _, err := load(home)
	if err != nil {
		return err
	}

	removeOwn(doc)

	hooks, isMap := doc[hooksKey].(map[string]any)
	if !isMap {
		hooks = map[string]any{}
		doc[hooksKey] = hooks
	}

	for _, event := range neededEvents() {
		groups, _ := hooks[event].([]any)

		hooks[event] = append(groups, map[string]any{
			hooksKey: []any{map[string]any{
				"type": "command", commandKey: Command(program), "timeout": hookTimeout,
			}},
		})
	}

	return save(home, doc, mode)
}

func Remove(home string) error {
	doc, mode, found, err := load(home)
	if err != nil || !found {
		return err
	}

	if removeOwn(doc) == 0 {
		return nil
	}

	return save(home, doc, mode)
}

func Installed(home string) (bool, error) {
	doc, _, found, err := load(home)
	if err != nil || !found {
		return false, err
	}

	for _, event := range neededEvents() {
		_, own := dropOwn(groupsOf(doc, event))
		if own == 0 {
			return false, nil
		}
	}

	return true, nil
}

func HasOwn(home string) (bool, error) {
	doc, _, found, err := load(home)
	if err != nil || !found {
		return false, err
	}

	hooks, _ := doc[hooksKey].(map[string]any)

	for event := range hooks {
		_, own := dropOwn(groupsOf(doc, event))
		if own > 0 {
			return true, nil
		}
	}

	return false, nil
}
