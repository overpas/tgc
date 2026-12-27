package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReadSettingsMessageNamesKeepDaysAndItsLimits(t *testing.T) {
	t.Parallel()

	_, err := ReadSettings("keep-days: 400\n")

	var setting SettingError

	if !errors.As(err, &setting) {
		t.Fatalf("ReadSettings() error = %v, want a setting error", err)
	}

	want := `keep-days must be a whole number from 1 to 365, or never, not "400"`
	if setting.Detail != want {
		t.Fatalf("detail = %q, want %q", setting.Detail, want)
	}
}

func TestEachSettingOfTheTableHasALineAndChoicesInTheList(t *testing.T) {
	t.Parallel()

	lines := defaultSettings().Lines()

	for index, entry := range settingTable() {
		choices, err := ChoicesOf(entry.name)

		if lines[index].Name != entry.name || err != nil || choices.Hint == "" ||
			len(choices.Common) == 0 {
			t.Fatalf("setting %s: line %+v, choices %+v, %v, want a line and choices", entry.name,
				lines[index], choices, err)
		}
	}
}

func TestEachSettingDefaultOfTheTableGoesThroughTheReaderAndBack(t *testing.T) {
	t.Parallel()

	for _, entry := range settingTable() {
		read, err := ReadSettings(entry.name + ": " + entry.fallback + "\n")
		if err != nil || read.Value(entry.name) != entry.fallback ||
			defaultSettings().Value(entry.name) != entry.fallback {
			t.Fatalf("setting %s: default %q read as %q, %v", entry.name, entry.fallback,
				read.Value(entry.name), err)
		}
	}
}

func TestEachCommonValueOfTheTableGoesThroughTheChangeAndTheReader(t *testing.T) {
	t.Parallel()

	for _, entry := range settingTable() {
		dir := Dir{path: t.TempDir()}

		for _, value := range entry.common {
			changed, err := dir.ChangeSetting(entry.name, value)
			if err != nil || changed.Value != value {
				t.Fatalf("ChangeSetting(%s, %s) = %+v, %v, want the value", entry.name, value, changed, err)
			}

			loaded, err := dir.LoadSettings()
			if err != nil {
				t.Fatalf("LoadSettings() after %s %s: %v", entry.name, value, err)
			}

			for _, line := range loaded.Lines() {
				if line.Name == entry.name && line.Value != value {
					t.Fatalf("list value of %s = %q, want %q", entry.name, line.Value, value)
				}
			}
		}
	}
}

func TestABadValueOfEachSettingOfTheTableChangesNothing(t *testing.T) {
	t.Parallel()

	for _, entry := range settingTable() {
		dir := Dir{path: t.TempDir()}

		err := os.WriteFile(
			filepath.Join(dir.path, "settings"), []byte(entry.name+": "+entry.common[0]+"\n"), 0o600,
		)
		if err != nil {
			t.Fatal(err)
		}

		before, _ := dir.SettingsContent()

		_, err = dir.ChangeSetting(entry.name, "x")
		after, _ := dir.SettingsContent()

		setting, isSetting := errors.AsType[SettingError](err)
		if !isSetting || !strings.Contains(setting.Detail, entry.name) || after != before {
			t.Fatalf("bad value of %s: error %v, file %q, want a message that names it and no change",
				entry.name, err, after)
		}
	}
}

func TestChangeSettingReplacesOnlyTheNamedLineAndKeepsTheOthers(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "settings"), []byte("keep-days: 7\nfolders:   5\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, err = dir.ChangeSetting("keep-days", "30")
	if err != nil {
		t.Fatal(err)
	}

	got, _ := dir.SettingsContent()
	if want := "keep-days: 30\nfolders:   5\n"; got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestChangeSettingAddsAMissingLine(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "settings"), []byte("folders: 5\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, err = dir.ChangeSetting("keep-days", "30")
	if err != nil {
		t.Fatal(err)
	}

	got, _ := dir.SettingsContent()
	if want := "folders: 5\nkeep-days: 30\n"; got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestChangeSettingRewritesTheOldNameAndDropsDuplicateLines(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	err := os.WriteFile(
		filepath.Join(path, "settings"),
		[]byte("keep days: 7\nfolders: 5\nkeep-days: 90\nkeep days: 3\n"), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = dir.ChangeSetting("keep-days", "30")
	if err != nil {
		t.Fatal(err)
	}

	got, _ := dir.SettingsContent()
	if want := "keep-days: 30\nfolders: 5\n"; got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestChangeSettingWithAnUnknownNameChangesNothingAndListsTheNames(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "settings"), []byte("folders: 5\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, changeErr := dir.ChangeSetting("nope", "1")

	var setting SettingError

	if !errors.As(changeErr, &setting) ||
		!strings.Contains(setting.Detail, "folders") || !strings.Contains(setting.Detail, "keep-days") {
		t.Fatalf("error = %v, want a message that lists the setting names", changeErr)
	}

	got, _ := dir.SettingsContent()
	if got != "folders: 5\n" {
		t.Fatalf("file = %q, want it unchanged", got)
	}
}

func TestChangeSettingRefusesWhenAnotherSettingHasABadLine(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "settings"), []byte("folders: 500\nkeep-days: 7\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, changeErr := dir.ChangeSetting("keep-days", "30")

	var setting SettingError

	if !errors.As(changeErr, &setting) || !strings.Contains(setting.Detail, "folders") {
		t.Fatalf("error = %v, want the message about folders", changeErr)
	}

	got, _ := dir.SettingsContent()
	if got != "folders: 500\nkeep-days: 7\n" {
		t.Fatalf("file = %q, want it unchanged", got)
	}

	_, repairErr := dir.ChangeSetting("folders", "20")
	if repairErr != nil {
		t.Fatalf("ChangeSetting(folders, 20) = %v, want the repair to work", repairErr)
	}

	got, _ = dir.SettingsContent()
	if got != "folders: 20\nkeep-days: 7\n" {
		t.Fatalf("file = %q, want the repaired line", got)
	}
}

func TestChangeSettingMakesTheFolderWhenItIsMissing(t *testing.T) {
	t.Parallel()

	dir := Dir{path: filepath.Join(t.TempDir(), "tgc")}

	_, err := dir.ChangeSetting("folders", "20")
	if err != nil {
		t.Fatal(err)
	}

	got, _ := dir.SettingsContent()
	if got != "folders: 20\n" {
		t.Fatalf("file = %q, want the new line", got)
	}
}

func TestChangeSettingRefusesAValueWithASecondLine(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	_, err := dir.ChangeSetting("keep-days", "30\nfolders: 5")

	_, isSetting := errors.AsType[SettingError](err)
	if !isSetting {
		t.Fatalf("error = %v, want a setting error", err)
	}

	got, _ := dir.SettingsContent()
	if got != "" {
		t.Fatalf("file = %q, want no file content", got)
	}
}

func TestParallelChangesOfTwoSettingsKeepBoth(t *testing.T) {
	t.Parallel()

	const rounds = 20

	for round := range rounds {
		dir := Dir{path: t.TempDir()}

		var running sync.WaitGroup

		running.Go(func() { _, _ = dir.ChangeSetting("folders", strconv.Itoa(round+1)) })
		running.Go(func() { _, _ = dir.ChangeSetting("keep-days", strconv.Itoa(round+1)) })
		running.Wait()

		got, err := dir.LoadSettings()
		if err != nil || got.Folders != round+1 || got.KeepDays != round+1 {
			t.Fatalf("round %d: settings = %+v, %v, want both changes", round, got, err)
		}
	}
}

func TestChangeSettingWritesAndReturnsTheValueInUse(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	line, err := dir.ChangeSetting("keep-days", "+030")
	if err != nil {
		t.Fatal(err)
	}

	content, _ := dir.SettingsContent()
	if line.Value != "30" || content != "keep-days: 30\n" {
		t.Fatalf("answer %q and file %q, want 30 and %q", line.Value, content, "keep-days: 30\n")
	}
}

func TestChangeSettingFailsWhenAnotherProcessKeepsTheLock(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	lock, err := dir.lockFile(settingsLockFile)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = lock.Release() }()

	_, err = dir.ChangeSetting("folders", "5")

	if !errors.Is(err, errSettingsBusy) {
		t.Fatalf("ChangeSetting() error = %v, want the message about the other process", err)
	}
}

func TestChangeSettingWaitsForAShortLock(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	lock, err := dir.lockFile(settingsLockFile)
	if err != nil {
		t.Fatal(err)
	}

	time.AfterFunc(100*time.Millisecond, func() { _ = lock.Release() })

	_, err = dir.ChangeSetting("folders", "5")
	if err != nil {
		t.Fatalf("ChangeSetting() error = %v, want none", err)
	}
}

func TestSettingsValueGivesTheCurrentValueOfOneSetting(t *testing.T) {
	t.Parallel()

	settings, err := ReadSettings("keep-days: never\nfolders: 5\n")
	if err != nil {
		t.Fatal(err)
	}

	got := []string{settings.Value("keep-days"), settings.Value("folders"), settings.Value("nope")}
	if !slices.Equal(got, []string{"never", "5", ""}) {
		t.Fatalf("values = %q, want never, 5 and empty", got)
	}
}

func TestTheVoiceAnswersSettingIsOffUntilTheOwnerTurnsItOn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{"no line", "", false},
		{"on", "voice-answers: on\n", true},
		{"off", "voice-answers: off\n", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			settings, err := ReadSettings(test.content)

			if err != nil || settings.VoiceAnswers != test.want {
				t.Fatalf("voice answers = %v, %v, want %v", settings.VoiceAnswers, err, test.want)
			}
		})
	}
}

func TestAWrongVoiceAnswersValueSaysWhichValuesThereAre(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	_, err := dir.ChangeSetting("voice-answers", "yes")

	got, _ := SettingMessage(err)
	if got != `voice-answers must be on or off, not "yes"` {
		t.Fatalf("message = %q", got)
	}
}

func TestTheReadableTitlesSettingIsOnUntilTheOwnerTurnsItOff(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{"no line", "", true},
		{"on", "readable-titles: on\n", true},
		{"off", "readable-titles: off\n", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			settings, err := ReadSettings(test.content)

			if err != nil || settings.ReadableTitles != test.want {
				t.Fatalf("readable titles = %v, %v, want %v", settings.ReadableTitles, err, test.want)
			}
		})
	}
}

func TestAWrongReadableTitlesValueSaysWhichValuesThereAre(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	_, err := dir.ChangeSetting("readable-titles", "maybe")

	got, _ := SettingMessage(err)
	if got != `readable-titles must be on or off, not "maybe"` {
		t.Fatalf("message = %q", got)
	}
}

func TestOpenAtDeskTakesTerminalOrDesktopAppAndRefusesAnotherValue(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	before, beforeErr := dir.LoadSettings()
	_, changeErr := dir.ChangeSetting("open-at-desk", "desktop-app")
	after, afterErr := dir.LoadSettings()
	_, refusedErr := dir.ChangeSetting("open-at-desk", "window")
	content, contentErr := dir.SettingsContent()

	err := errors.Join(beforeErr, changeErr, afterErr, contentErr)
	message, _ := SettingMessage(refusedErr)

	if err != nil || before.Value("open-at-desk") != "terminal" || !after.OpensDesktopApp ||
		message != `open-at-desk must be terminal or desktop-app, not "window"` ||
		content != "open-at-desk: desktop-app\n" {
		t.Fatalf("default %q, after %+v, refusal %q, file %q, %v", before.Value("open-at-desk"),
			after, message, content, err)
	}
}
