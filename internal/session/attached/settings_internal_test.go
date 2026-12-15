package attached

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const (
	otherStop    = `{"matcher":"","hooks":[{"type":"command","command":"/usr/bin/other-tool stop"}]}`
	settingsName = ".claude/settings.json"
)

func TestInstallKeepsOtherKeysAndHooks(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude", 0o750)
	}

	if err == nil {
		err = root.WriteFile(settingsName, []byte(
			`{"theme":"dark","count":12345678901234567890,"hooks":{"Stop":[`+otherStop+`]}}`,
		), 0o400)
	}

	if err != nil {
		t.Fatal(err)
	}

	installErr := Install(home, "/opt/tgc")
	data, readErr := root.ReadFile(settingsName)
	info, statErr := root.Stat(settingsName)

	if installErr != nil || readErr != nil || statErr != nil {
		t.Fatalf("Install() = %v, %v, %v", installErr, readErr, statErr)
	}

	var doc map[string]any

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	hooks, _ := doc["hooks"].(map[string]any)
	stop, _ := hooks["Stop"].([]any)

	if doc["theme"] != "dark" || len(stop) != 2 || !strings.Contains(string(data), "other-tool stop") {
		t.Fatalf("settings lost data:\n%s", data)
	}

	if !strings.Contains(string(data), "12345678901234567890") {
		t.Fatalf("settings changed a number:\n%s", data)
	}

	if info.Mode().Perm() != 0o400 {
		t.Fatalf("mode = %v, want 0400", info.Mode().Perm())
	}

	for _, event := range neededEvents() {
		if _, found := hooks[event]; !found {
			t.Fatalf("event %s has no hook:\n%s", event, data)
		}
	}
}

func TestInstallIntoAMissingFileMakesItPrivate(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := Install(home, "/opt/tgc")
	info, statErr := root.Stat(settingsName)

	if rootErr != nil || err != nil || statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("Install() = %v, %v, %v, mode %v", rootErr, err, statErr, info)
	}
}

func TestInstallTwiceAddsNoSecondCopyAndReplacesAnOldPath(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	first := Install(home, "/old/place/tgc")
	second := Install(home, "/new place/tgc")
	third := Install(home, "/new place/tgc")

	data, err := root.ReadFile(settingsName)
	if rootErr != nil || first != nil || second != nil || third != nil || err != nil {
		t.Fatalf("Install() = %v, %v, %v, %v, %v", rootErr, first, second, third, err)
	}

	text := string(data)

	if strings.Count(text, `"\"/new place/tgc\" hook"`) != len(handledEvents())-1 ||
		strings.Contains(text, "/old/place") {
		t.Fatalf("settings = %s", text)
	}
}

func TestRemoveDropsOnlyOwnHooksAndEmptyArrays(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude", 0o750)
	}

	if err == nil {
		err = root.WriteFile(
			settingsName, []byte(`{"theme":"dark","hooks":{"Stop":[`+otherStop+`]}}`), 0o600,
		)
	}

	if err == nil {
		err = Install(home, "/opt/tgc")
	}

	if err != nil {
		t.Fatal(err)
	}

	removeErr := Remove(home)
	data, readErr := root.ReadFile(settingsName)

	if removeErr != nil || readErr != nil {
		t.Fatalf("Remove() = %v, %v", removeErr, readErr)
	}

	var doc map[string]any

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	hooks, _ := doc["hooks"].(map[string]any)

	if doc["theme"] != "dark" || len(hooks) != 1 || strings.Contains(string(data), "tgc") {
		t.Fatalf("settings after remove = %s", data)
	}
}

func TestRemoveDropsTheEmptyHooksKey(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = Install(home, "/opt/tgc")
	}

	if err == nil {
		err = Remove(home)
	}

	data, readErr := root.ReadFile(settingsName)
	if err != nil || readErr != nil || strings.Contains(string(data), "hooks") {
		t.Fatalf("Remove() = %v, %v, settings %s", err, readErr, data)
	}
}

func TestRemoveFromAMissingFileDoesNothing(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := Remove(home)
	_, statErr := root.Stat(settingsName)

	if rootErr != nil || err != nil || statErr == nil {
		t.Fatalf("Remove() = %v, %v, stat %v", rootErr, err, statErr)
	}
}

func TestInstalledTellsWhenAHookIsMissing(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	missingBefore, missingErr := Installed(home)

	err := Install(home, "/opt/tgc")
	if err != nil || rootErr != nil {
		t.Fatal(err, rootErr)
	}

	completeNow, completeErr := Installed(home)

	data, err := root.ReadFile(settingsName)
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	hooks, _ := doc["hooks"].(map[string]any)
	delete(hooks, hookStop)

	data, err = json.Marshal(doc)
	if err == nil {
		err = root.WriteFile(settingsName, data, 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	oneMissing, oneErr := Installed(home)

	if missingBefore || missingErr != nil || !completeNow || completeErr != nil {
		t.Fatalf("Installed() = %v %v, %v %v", missingBefore, missingErr, completeNow, completeErr)
	}

	if oneMissing || oneErr != nil {
		t.Fatalf("Installed() with no Stop hook = %v %v", oneMissing, oneErr)
	}
}

func TestInvalidSettingsGiveAnErrorAndStayAsTheyAre(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude", 0o750)
	}

	if err == nil {
		err = root.WriteFile(settingsName, []byte("{not json"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	installErr := Install(home, "/opt/tgc")
	removeErr := Remove(home)
	_, checkErr := Installed(home)
	data, readErr := root.ReadFile(settingsName)

	if installErr == nil || removeErr == nil || checkErr == nil || readErr != nil ||
		string(data) != "{not json" {
		t.Fatalf("errors = %v, %v, %v, file %q, %v", installErr, removeErr, checkErr, data, readErr)
	}
}

func TestInstallWritesTheWaitingFormForThePermissionEventAndAReportingHookForFinishedTools(
	t *testing.T,
) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := Install(home, "/opt/tgc")
	data, readErr := root.ReadFile(settingsName)

	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}

	jsonErr := json.Unmarshal(data, &doc)
	if rootErr != nil || err != nil || readErr != nil || jsonErr != nil {
		t.Fatalf("Install() = %v, %v, %v, %v", rootErr, err, readErr, jsonErr)
	}

	permission := doc.Hooks["PermissionRequest"]
	finished := doc.Hooks["PostToolUse"]

	if len(permission) != 1 || len(finished) != 1 ||
		permission[0].Hooks[0].Command != `"/opt/tgc" hook ask` ||
		permission[0].Hooks[0].Timeout != 86400 ||
		finished[0].Hooks[0].Command != `"/opt/tgc" hook` ||
		finished[0].Hooks[0].Timeout != 10 {
		t.Fatalf("permission and finished hooks = %+v and %+v", permission, finished)
	}
}

func TestInstallWritesTheCompactionHookOnceAndRemoveDropsIt(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	installErr := Install(home, "/opt/tgc")
	again := Install(home, "/opt/tgc")
	data, readErr := root.ReadFile(settingsName)
	removeErr := Remove(home)
	left, leftErr := HasOwn(home)

	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}

	jsonErr := json.Unmarshal(data, &doc)
	if rootErr != nil || installErr != nil || again != nil || readErr != nil || removeErr != nil ||
		leftErr != nil || jsonErr != nil {
		t.Fatalf("errors = %v %v %v %v %v %v %v",
			rootErr, installErr, again, readErr, removeErr, leftErr, jsonErr)
	}

	compact := doc.Hooks["PreCompact"]

	if len(compact) != 1 || compact[0].Hooks[0].Command != `"/opt/tgc" hook` ||
		compact[0].Hooks[0].Timeout != 10 || left {
		t.Fatalf("compaction hooks = %+v, left %v, want one hook that Remove drops", compact, left)
	}
}

func TestSettingsWithTheReportingHooksOnlyCountAsDeskSessionsOnAndApprovalsOff(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude", 0o750)
	}

	events := neededEvents()
	groups := make([]string, 0, len(events))

	for _, event := range events {
		groups = append(groups,
			`"`+event+`":[{"hooks":[{"type":"command","command":"\"/opt/tgc\" hook"}]}]`)
	}

	if err == nil {
		err = root.WriteFile(
			settingsName, []byte(`{"hooks":{`+strings.Join(groups, ",")+`}}`), 0o600,
		)
	}

	if err != nil {
		t.Fatal(err)
	}

	desk, deskErr := Installed(home)
	approvals, approvalsErr := ApprovalsInstalled(home)

	if !desk || deskErr != nil || approvals || approvalsErr != nil {
		t.Fatalf("Installed() = %v, %v; ApprovalsInstalled() = %v, %v",
			desk, deskErr, approvals, approvalsErr)
	}
}

func TestInstallCountsApprovalsOnAndRemoveDropsBothForms(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	installErr := Install(home, "/opt/tgc")
	again := Install(home, "/opt/tgc")
	approvals, approvalsErr := ApprovalsInstalled(home)
	desk, deskErr := Installed(home)
	data, readErr := root.ReadFile(settingsName)
	removeErr := Remove(home)
	left, leftErr := HasOwn(home)

	if rootErr != nil || installErr != nil || again != nil || approvalsErr != nil ||
		deskErr != nil || readErr != nil || removeErr != nil || leftErr != nil {
		t.Fatalf("errors = %v %v %v %v %v %v %v %v",
			rootErr, installErr, again, approvalsErr, deskErr, readErr, removeErr, leftErr)
	}

	if !approvals || !desk || strings.Count(string(data), `hook ask`) != 1 || left {
		t.Fatalf("approvals %v, desk %v, left %v, settings %s", approvals, desk, left, data)
	}
}
