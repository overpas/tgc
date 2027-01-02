package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSaveStateKeepsOldFileWhenWriteFails(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	var first State

	first.OwnerID = 7
	first.Projects = map[string]Project{
		"/a": {Group: Group{ChannelID: 1, AccessHash: 0, BotAdded: false}, Linked: false},
	}

	err := dir.SaveState(first)
	if err != nil {
		t.Fatal(err)
	}

	readOnly := fs.FileMode(0o5) << 6

	err = os.Chmod(path, readOnly)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(path, readOnly|fs.FileMode(0o2)<<6) })

	var second State

	second.OwnerID = 8

	saveErr := dir.SaveState(second)
	if saveErr == nil {
		t.Fatal("SaveState succeeded in a read-only folder")
	}

	got, found, err := dir.LoadState()
	if err != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, err)
	}

	if got.OwnerID != 7 || got.Projects["/a"].Group.ChannelID != 1 {
		t.Fatalf("state = %+v, want the first state", got)
	}
}

func TestLoadStateRoundTrip(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	_, found, err := dir.LoadState()
	if err != nil || found {
		t.Fatalf("empty LoadState() = %v, %v", found, err)
	}

	want := State{
		ArchivesSince: time.Time{},
		Version:       0, OwnerID: 7, BotUserName: "b_bot", CommunityChannelID: 4,
		CommunityAccessHash: 8, Group: Group{ChannelID: 5, AccessHash: 6, BotAdded: true},
		MainLinked: true,
		Projects: map[string]Project{
			"/p": {Group: Group{ChannelID: 9, AccessHash: 0, BotAdded: true}, Linked: false},
		},
		Sessions: nil,
	}

	err = dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, found, err := dir.LoadState()
	if err != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, err)
	}

	want.Version = got.Version
	if got.OwnerID != want.OwnerID || got.BotUserName != want.BotUserName ||
		got.CommunityChannelID != want.CommunityChannelID ||
		got.CommunityAccessHash != want.CommunityAccessHash ||
		got.Group != want.Group || !got.MainLinked ||
		got.Projects["/p"] != want.Projects["/p"] {
		t.Fatalf("state = %+v, want %+v", got, want)
	}
}

func TestLoadStateRefusesUnknownVersion(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "state.json"), []byte(`{"version":99}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _, loadErr := dir.LoadState()

	if !errors.Is(loadErr, errUnknownVersion) {
		t.Fatalf("LoadState() error = %v, want ErrUnknownVersion", loadErr)
	}
}

func TestLoadSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content *string
		want    int
		wantErr bool
	}{
		{name: "missing file gives the default", content: nil, want: 10, wantErr: false},
		{name: "value 25", content: new("folders: 25\n"), want: 25, wantErr: false},
		{name: "value 0", content: new("folders: 0\n"), want: 0, wantErr: true},
		{name: "value 101", content: new("folders: 101\n"), want: 0, wantErr: true},
		{name: "value abc", content: new("folders: abc\n"), want: 0, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := t.TempDir()

			dir := Dir{path: path}

			if test.content != nil {
				err := os.WriteFile(filepath.Join(path, "settings"), []byte(*test.content), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			var setting SettingError

			got, loadErr := dir.LoadSettings()

			if test.wantErr {
				if !errors.As(loadErr, &setting) || !strings.Contains(loadErr.Error(), "folders") {
					t.Fatalf("LoadSettings() error = %v, want a message that names folders", loadErr)
				}

				return
			}

			if loadErr != nil || got.Folders != test.want {
				t.Fatalf("LoadSettings() = %d, %v, want %d", got.Folders, loadErr, test.want)
			}
		})
	}
}

func TestEnsureSettingsWritesDefaultOnce(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "settings"), []byte("folders: 3\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = dir.EnsureSettings()
	if err != nil {
		t.Fatal(err)
	}

	got, err := dir.LoadSettings()
	if err != nil || got.Folders != 3 {
		t.Fatalf("LoadSettings() = %d, %v, want 3", got.Folders, err)
	}
}

func TestLockRefusesSecondHolder(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	first, err := dir.Lock()
	if err != nil {
		t.Fatal(err)
	}

	_, secondErr := dir.Lock()

	if !errors.Is(secondErr, ErrLocked) {
		t.Fatalf("second Lock() error = %v, want ErrLocked", secondErr)
	}

	err = first.Release()
	if err != nil {
		t.Fatal(err)
	}

	third, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() after release: %v", err)
	}

	_ = third.Release()
}

func TestLoadSettingsKeepDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content *string
		want    int
		forever bool
		wantErr bool
	}{
		{"no line gives 14 days", new("folders: 5\n"), 14, false, false},
		{"value 30", new("keep-days: 30\n"), 30, false, false},
		{"old name value 30", new("keep days: 30\n"), 30, false, false},
		{"never gives no deletion", new("keep-days: never\n"), 14, true, false},
		{"old name never", new("keep days: never\n"), 14, true, false},
		{"value 0", new("keep-days: 0\n"), 0, false, true},
		{"value 366", new("keep-days: 366\n"), 0, false, true},
		{"old name value 366", new("keep days: 366\n"), 0, false, true},
		{"value x", new("keep-days: x\n"), 0, false, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := t.TempDir()

			dir := Dir{path: path}

			err := os.WriteFile(filepath.Join(path, "settings"), []byte(*test.content), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			var setting SettingError

			got, loadErr := dir.LoadSettings()

			if test.wantErr {
				if !errors.As(loadErr, &setting) || !strings.Contains(loadErr.Error(), "keep-days") {
					t.Fatalf("LoadSettings() error = %v, want a message that names keep-days", loadErr)
				}

				return
			}

			if loadErr != nil || got.KeepDays != test.want || got.KeepForever != test.forever {
				t.Fatalf(
					"LoadSettings() = %d, %v, %v, want %d, %v",
					got.KeepDays, got.KeepForever, loadErr, test.want, test.forever,
				)
			}
		})
	}
}

func TestLoadStateReadsVersionOneWithoutSessions(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	old := `{"version":1,"ownerId":7,"projects":{"/p":{"group":{"channelId":9},"linked":true}}}`

	err := os.WriteFile(filepath.Join(path, "state.json"), []byte(old), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	got, found, loadErr := dir.LoadState()

	if loadErr != nil || !found {
		t.Fatalf("LoadState() = %v, %v", found, loadErr)
	}

	if got.OwnerID != 7 || got.Projects["/p"].Group.ChannelID != 9 || len(got.Sessions) != 0 {
		t.Fatalf("state = %+v, want the project and no sessions", got)
	}
}

func TestLoadStateKeepsSessions(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{
		{
			ID: "a", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Fix it",
			Status: StatusOpen, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
			EndedAt: time.Time{}, ProcessID: 42, ProgressMessageID: 17, Prompted: true, Desk: false,
			ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
			StatusLine: StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		},
		{
			ID: "b", Folder: "/p", ChatID: -100, ThreadID: 4, TopicName: "Old",
			Status: StatusEnded, StartedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
			EndedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), ProcessID: 0,
			ProgressMessageID: 0, Prompted: false, Desk: false,
			ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
			StatusLine: StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		},
	}

	err := dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !slices.Equal(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateRefusesVersionThree(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	err := os.WriteFile(filepath.Join(path, "state.json"), []byte(`{"version":3}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _, loadErr := dir.LoadState()

	if !errors.Is(loadErr, errUnknownVersion) {
		t.Fatalf("LoadState() error = %v, want an unknown version error", loadErr)
	}
}

const refusedToken = "Telegram refuses the bot token"

func TestLoadRunReturnsWhatSaveRunWrote(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	before, loadBeforeErr := dir.LoadRun()
	started := time.Date(2026, 12, 8, 9, 14, 0, 0, time.UTC)

	saveErr := dir.SaveRun(Run{StartedAt: started, Problem: refusedToken, SecretsUnread: false})

	got, loadAfterErr := dir.LoadRun()

	if loadBeforeErr != nil || !before.StartedAt.IsZero() || before.Problem != "" ||
		saveErr != nil || loadAfterErr != nil {
		t.Fatalf("errors = %v, %v, %v, before %+v", loadBeforeErr, saveErr, loadAfterErr, before)
	}

	if !got.StartedAt.Equal(started) || got.Problem != refusedToken {
		t.Fatalf("LoadRun() = %+v, want the saved run", got)
	}
}

func TestRecordProblemKeepsTheStartTime(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	started := time.Date(2026, 12, 8, 9, 14, 0, 0, time.UTC)

	saveErr := dir.SaveRun(Run{StartedAt: started, Problem: "", SecretsUnread: false})
	recordErr := dir.RecordProblem(refusedToken, false)
	got, loadErr := dir.LoadRun()

	if saveErr != nil || recordErr != nil || loadErr != nil {
		t.Fatalf("errors = %v, %v, %v", saveErr, recordErr, loadErr)
	}

	if !got.StartedAt.Equal(started) || got.Problem != refusedToken {
		t.Fatalf("LoadRun() = %+v, want the start time and the problem", got)
	}
}

func TestSaveRunReplacesTheFileAndLeavesNoTemporaryFile(t *testing.T) {
	t.Parallel()

	path := t.TempDir()

	dir := Dir{path: path}

	firstErr := dir.SaveRun(Run{StartedAt: time.Time{}, Problem: "first", SecretsUnread: false})
	secondErr := dir.SaveRun(Run{StartedAt: time.Time{}, Problem: "second", SecretsUnread: false})

	got, loadErr := dir.LoadRun()
	entries, listErr := os.ReadDir(path)

	if firstErr != nil || secondErr != nil || loadErr != nil || listErr != nil {
		t.Fatalf("errors = %v, %v, %v, %v", firstErr, secondErr, loadErr, listErr)
	}

	if got.Problem != "second" || len(entries) != 1 || entries[0].Name() != "run.json" {
		t.Fatalf("LoadRun() = %+v, files = %v, want the second run and no temporary file", got, entries)
	}
}

func TestRemoveDeletesTheFolderOfTgc(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tgc")

	dir := Dir{path: path}

	var state State

	saveErr := dir.SaveState(state)

	removeErr := dir.Remove()
	_, statErr := os.Stat(path)

	if saveErr != nil || removeErr != nil || !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Remove() = %v, %v, stat %v, want the folder gone", saveErr, removeErr, statErr)
	}
}

func TestReadingAMissingFolderMakesNoFolder(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tgc")
	dir := Dir{path: path}

	_, stateFound, stateErr := dir.LoadState()
	_, runErr := dir.LoadRun()
	_, settingsErr := dir.LoadSettings()
	locked, lockedErr := dir.Locked()
	_, statErr := os.Stat(path)

	if stateFound || stateErr != nil || runErr != nil || settingsErr != nil || locked ||
		lockedErr != nil || !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("state %v %v, run %v, settings %v, locked %v %v, stat %v, want no folder",
			stateFound, stateErr, runErr, settingsErr, locked, lockedErr, statErr)
	}
}

func TestLockedSeesTheHolderOfTheLock(t *testing.T) {
	t.Parallel()

	dir := Dir{path: filepath.Join(t.TempDir(), "tgc")}

	lock, err := dir.Lock()
	if err != nil {
		t.Fatal(err)
	}

	held, heldErr := dir.Locked()
	releaseErr := lock.Release()
	free, freeErr := dir.Locked()

	if !held || heldErr != nil || releaseErr != nil || free || freeErr != nil {
		t.Fatalf("Locked() = %v, %v while held, release %v, then %v, %v, want true then false",
			held, heldErr, releaseErr, free, freeErr)
	}
}

func TestLoadStateReadsAVersionTwoFileWithNoDeskMark(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	root, err := os.OpenRoot(path)
	if err == nil {
		err = root.WriteFile(stateFile, []byte(
			`{"version":2,"ownerId":7,"sessions":[{"id":"a","folder":"/p","chatId":-100,`+
				`"threadId":3,"topicName":"Fix it","status":"open","processId":42}]}`,
		), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	got, found, loadErr := dir.LoadState()

	if loadErr != nil || !found || len(got.Sessions) != 1 || got.Sessions[0].Desk {
		t.Fatalf("LoadState() = %+v, %v, %v, want one session with no desk mark", got, found, loadErr)
	}
}

func TestLoadStateKeepsTheDeskMarkOfASession(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{{
		ID: "local_x", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Desk work",
		Status: StatusOpen, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		EndedAt: time.Time{}, ProcessID: 42, ProgressMessageID: 0, Prompted: false, Desk: true,
		ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
		StatusLine: StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}}

	err := dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !slices.Equal(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateKeepsTheConversationIDOfADeskSession(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{{
		ID: "local_x", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Desk work",
		Status: StatusEnded, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		EndedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), ProcessID: 0,
		ProgressMessageID: 0, Prompted: true, Desk: true, ConversationID: "conversation-1",
		StartID: "", FreshConversation: false,
		WorkFolder: "/p/sub", OwnerNamed: false,
		StatusLine: StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}}

	err := dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !slices.Equal(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateReadsAVersionTwoFileWithNoConversationID(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	root, err := os.OpenRoot(path)
	if err == nil {
		err = root.WriteFile(stateFile, []byte(
			`{"version":2,"ownerId":7,"sessions":[{"id":"local_x","folder":"/p","chatId":-100,`+
				`"threadId":3,"topicName":"Desk work","status":"ended","desk":true}]}`,
		), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	got, found, loadErr := dir.LoadState()

	if loadErr != nil || !found || len(got.Sessions) != 1 || got.Sessions[0].ConversationID != "" ||
		got.Sessions[0].WorkFolder != "" ||
		!got.Sessions[0].Desk {
		t.Fatalf(
			"LoadState() = %+v, %v, %v, want one desk session with no conversation id",
			got, found, loadErr,
		)
	}
}

const (
	jpgName = "picture.jpg"
	pngName = "picture.png"
)

func TestLoadPictureReadsTheFileOfTheOwner(t *testing.T) {
	t.Parallel()

	jpeg := []byte("\xff\xd8\xff\xe0 jpeg body")
	png := []byte("\x89PNG\r\n\x1a\n png body")

	large := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 10<<20)...)

	tests := []struct {
		name      string
		files     map[string][]byte
		link      bool
		wantName  string
		wantData  []byte
		wantFound bool
		wantError bool
	}{
		{
			name: "jpg", files: map[string][]byte{jpgName: jpeg}, link: false,
			wantName: jpgName, wantData: jpeg, wantFound: true, wantError: false,
		},
		{
			name: "png", files: map[string][]byte{pngName: png}, link: false,
			wantName: pngName, wantData: png, wantFound: true, wantError: false,
		},
		{
			name: "jpg before png", files: map[string][]byte{jpgName: jpeg, pngName: png}, link: false,
			wantName: jpgName, wantData: jpeg, wantFound: true, wantError: false,
		},
		{
			name: "no file", files: map[string][]byte{}, link: false,
			wantName: "", wantData: nil, wantFound: false, wantError: false,
		},
		{
			name: "not an image", files: map[string][]byte{pngName: []byte("plain text")}, link: false,
			wantName: "", wantData: nil, wantFound: false, wantError: true,
		},
		{
			name: "linked file", files: nil, link: true,
			wantName: "", wantData: nil, wantFound: false, wantError: true,
		},
		{
			name: "too large", files: map[string][]byte{pngName: large}, link: false,
			wantName: "", wantData: nil, wantFound: false, wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := t.TempDir()

			for name, data := range test.files {
				err := os.WriteFile(filepath.Join(path, name), data, 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			if test.link {
				target := filepath.Join(t.TempDir(), "elsewhere.png")

				err := os.WriteFile(target, png, 0o600)
				if err != nil {
					t.Fatal(err)
				}

				err = os.Symlink(target, filepath.Join(path, pngName))
				if err != nil {
					t.Fatal(err)
				}
			}

			picture, found, err := Dir{path: path}.LoadPicture()

			if test.link && (err == nil || !strings.Contains(err.Error(), "copy the file")) {
				t.Fatalf("LoadPicture() error = %v, want the copy hint", err)
			}

			if (err != nil) != test.wantError || found != test.wantFound ||
				picture.Name != test.wantName || string(picture.Data) != string(test.wantData) {
				t.Fatalf(
					"LoadPicture() = %q, %v, %v, want %q, %v, error %v",
					picture.Name, found, err, test.wantName, test.wantFound, test.wantError,
				)
			}
		})
	}
}

func TestLoadReleaseCheckReturnsWhatSaveReleaseCheckWrote(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}
	want := ReleaseCheck{Latest: "0.2.0", Notified: "0.1.5"}

	err := dir.SaveReleaseCheck(want)
	if err != nil {
		t.Fatal(err)
	}

	got, err := dir.LoadReleaseCheck()
	if err != nil || got != want {
		t.Fatalf("LoadReleaseCheck() = %+v, %v, want %+v", got, err, want)
	}
}

func TestLoadReleaseCheckOfANewFolderIsEmpty(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	got, err := dir.LoadReleaseCheck()
	if err != nil || got != (ReleaseCheck{Latest: "", Notified: ""}) {
		t.Fatalf("LoadReleaseCheck() = %+v, %v, want an empty check", got, err)
	}
}

func TestConversationOfADeskSessionIsItsConversationID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		session  Session
		id       string
		prompted bool
	}{
		{"session of tgc", Session{
			ID: "a", Folder: "", ChatID: 0, ThreadID: 0, TopicName: "", Status: StatusOpen,
			StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0,
			Prompted: true, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
			WorkFolder: "", OwnerNamed: false,
			StatusLine: StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		}, "a", true},
		{"session of tgc with no prompt", Session{
			ID: "a", Folder: "", ChatID: 0, ThreadID: 0, TopicName: "", Status: StatusOpen,
			StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0,
			Prompted: false, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
			WorkFolder: "", OwnerNamed: false,
			StatusLine: StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		}, "a", false},
		{"desk session", Session{
			ID: "a", Folder: "", ChatID: 0, ThreadID: 0, TopicName: "", Status: StatusOpen,
			StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0,
			Prompted: false, Desk: true, ConversationID: "b", StartID: "", FreshConversation: false,
			WorkFolder: "", OwnerNamed: false,
			StatusLine: StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
		}, "b", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			id, prompted := test.session.Conversation()

			if id != test.id || prompted != test.prompted {
				t.Fatalf("Conversation() = %q %v, want %q %v", id, prompted, test.id, test.prompted)
			}
		})
	}
}

func TestLoadStateKeepsTheMarkOfATopicThatTheOwnerNamed(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{{
		ID: "a", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Login bug",
		Status: StatusOpen, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		EndedAt: time.Time{}, ProcessID: 42, ProgressMessageID: 0, Prompted: false, Desk: false,
		ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: true,
		StatusLine: StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}}

	err := dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !slices.Equal(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateReadsASessionWithNoMarkOfTheOwnerName(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}
	content := `{"version":2,"sessions":[{"id":"a","topicName":"Old"}]}`

	err := os.WriteFile(filepath.Join(path, "state.json"), []byte(content), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || len(got.Sessions) != 1 || got.Sessions[0].OwnerNamed ||
		got.Sessions[0].TopicName != "Old" {
		t.Fatalf("sessions = %+v, %v, want one record with no mark", got.Sessions, loadErr)
	}
}

func TestLoadStateKeepsTheStatusLineOfASession(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}

	var want State

	want.OwnerID = 7
	want.Sessions = []Session{{
		ID: "a", Folder: "/p", ChatID: -100, ThreadID: 3, TopicName: "Status",
		Status: StatusPaused, StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
		ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
		StatusLine: StatusLine{
			MessageID: 12, PinRequested: true, ShownText: "Opus 5.6 · high · Auto · main", Model: "Opus 5.6",
			Effort: "high", Mode: "Auto", Branch: "main",
		},
	}}

	err := dir.SaveState(want)
	if err != nil {
		t.Fatal(err)
	}

	got, _, loadErr := dir.LoadState()

	if loadErr != nil || !reflect.DeepEqual(got.Sessions, want.Sessions) {
		t.Fatalf("sessions = %+v, %v, want %+v", got.Sessions, loadErr, want.Sessions)
	}
}

func TestLoadStateReadsAVersionTwoFileWithNoStatusLine(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	dir := Dir{path: path}

	root, err := os.OpenRoot(path)
	if err == nil {
		err = root.WriteFile(stateFile, []byte(
			`{"version":2,"ownerId":7,"sessions":[{"id":"a","folder":"/p","chatId":-100,`+
				`"threadId":3,"topicName":"Status","status":"paused","prompted":true}]}`,
		), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	got, found, loadErr := dir.LoadState()

	if loadErr != nil || !found || len(got.Sessions) != 1 || got.Sessions[0].StatusLine != (StatusLine{
		MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
	}) ||
		got.Sessions[0].TopicName != "Status" || !got.Sessions[0].Prompted {
		t.Fatalf("LoadState() = %+v, %v, %v, want the session with no status", got, found, loadErr)
	}
}

func TestAStateWithNoFirstIDOfASessionStillLoads(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	err := os.WriteFile(filepath.Join(path, stateFile),
		[]byte(`{"version":2,"sessions":[{"id":"s1","status":"paused"}]}`), 0o600)

	state, found, loadErr := Dir{path: path}.LoadState()

	if err != nil || loadErr != nil || !found || len(state.Sessions) != 1 ||
		state.Sessions[0].ID != "s1" || state.Sessions[0].StartID != "" {
		t.Fatalf("state = %+v, found = %v, errors = %v %v", state, found, err, loadErr)
	}
}

func TestStateKeepsTheFirstStartWithArchivesAndLoadsWithoutIt(t *testing.T) {
	t.Parallel()

	dir := Dir{path: t.TempDir()}
	since := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	err := os.WriteFile(
		filepath.Join(dir.path, "state.json"), []byte(`{"version":2,"ownerId":7}`), 0o600,
	)
	if err != nil {
		t.Fatal(err)
	}

	old, found, err := dir.LoadState()
	if err != nil || !found || !old.ArchivesSince.IsZero() {
		t.Fatalf("LoadState() = %v, %v, %v", old.ArchivesSince, found, err)
	}

	old.ArchivesSince = since

	err = dir.SaveState(old)
	if err != nil {
		t.Fatal(err)
	}

	got, _, err := dir.LoadState()
	if err != nil || !got.ArchivesSince.Equal(since) {
		t.Fatalf("LoadState() = %v, %v, want %v", got.ArchivesSince, err, since)
	}
}
