package attached

import (
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	archivedKey          = "local_k"
	archivedConversation = "conv-1"
)

func TestArchivedTellsTheSessionsThatAreArchivedAndSinceWhen(t *testing.T) {
	t.Parallel()

	early := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	late := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	future := time.Now().AddDate(1, 0, 0)
	earlyText := early.Format(time.RFC3339Nano)
	lateText := late.Format(time.RFC3339Nano)
	earlyMillis := strconv.FormatInt(early.UnixMilli(), 10)
	lateMillis := strconv.FormatInt(late.UnixMilli(), 10)

	tests := []struct {
		name           string
		conversationID string
		mark           string
		desktop        string
		want           map[string]time.Time
	}{
		{
			name: "mark only", conversationID: archivedConversation,
			mark: `{"archived":true,"at":"` + earlyText + `","by":"sdk"}`, desktop: "",
			want: map[string]time.Time{archivedKey: early},
		},
		{
			name: "desktop record by key", conversationID: archivedConversation, mark: "",
			desktop: `{"sessionId":"local_k","cliSessionId":"other","isArchived":true,` +
				`"archiveSetAtMs":` + earlyMillis + `}`,
			want: map[string]time.Time{archivedKey: early},
		},
		{
			name: "desktop record by conversation id", conversationID: archivedConversation, mark: "",
			desktop: `{"sessionId":"local_other","cliSessionId":"conv-1","isArchived":true,` +
				`"archiveSetAtMs":` + earlyMillis + `}`,
			want: map[string]time.Time{archivedKey: early},
		},
		{
			name: "newer mark takes the session out of the archive", conversationID: archivedConversation,
			mark: `{"archived":false,"at":"` + lateText + `"}`,
			desktop: `{"sessionId":"local_k","isArchived":true,` +
				`"archiveSetAtMs":` + earlyMillis + `}`,
			want: map[string]time.Time{},
		},
		{
			name:           "newer desktop record takes the session out of the archive",
			conversationID: archivedConversation,
			mark:           `{"archived":true,"at":"` + earlyText + `"}`,
			desktop: `{"sessionId":"local_k","isArchived":false,` +
				`"archiveSetAtMs":` + lateMillis + `}`,
			want: map[string]time.Time{},
		},
		{
			name: "both archived takes the date of the desktop app", conversationID: archivedConversation,
			mark: `{"archived":true,"at":"` + lateText + `"}`,
			desktop: `{"sessionId":"local_k","isArchived":true,` +
				`"archiveSetAtMs":` + earlyMillis + `}`,
			want: map[string]time.Time{archivedKey: early},
		},
		{
			name: "no date", conversationID: archivedConversation, mark: `{"archived":true}`,
			desktop: `{"sessionId":"local_k","isArchived":true}`, want: map[string]time.Time{},
		},
		{
			name: "date in the future", conversationID: archivedConversation,
			mark: `{"archived":true,"at":"` + future.Format(time.RFC3339Nano) + `"}`,
			desktop: `{"sessionId":"local_k","isArchived":true,"archiveSetAtMs":` +
				strconv.FormatInt(future.UnixMilli(), 10) + `}`,
			want: map[string]time.Time{},
		},
		{
			name: "broken files", conversationID: archivedConversation, mark: `{"archived":tr`,
			desktop: `{"sessionId":"local_k",`, want: map[string]time.Time{},
		},
		{
			name: "no files", conversationID: archivedConversation, mark: "", desktop: "",
			want: map[string]time.Time{},
		},
		{
			name: "unsafe id", conversationID: "../conv-1",
			mark:    `{"archived":true,"at":"` + earlyText + `"}`,
			desktop: `{"sessionId":"local_k","isArchived":true,"archiveSetAtMs":` + earlyMillis + `}`,
			want:    map[string]time.Time{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			project := filepath.Join(home, ".claude", "projects", "-p")
			markFolder := filepath.Join(project, test.conversationID)
			appFolder := filepath.Join(home, desktopSessionsDir, "account", "organization")

			err := os.MkdirAll(markFolder, 0o700)
			if err != nil {
				t.Fatal(err)
			}

			err = os.MkdirAll(appFolder, 0o700)
			if err != nil {
				t.Fatal(err)
			}

			if test.mark != "" {
				err = os.WriteFile(filepath.Join(markFolder, "archived.json"), []byte(test.mark), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			if test.desktop != "" {
				record := filepath.Join(appFolder, "local_k.json")

				err = os.WriteFile(record, []byte(test.desktop), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			got := New(home).Archived(t.Context(), []StoppedSession{
				{Key: archivedKey, ConversationID: test.conversationID, Folder: "/p"},
			})

			if !maps.EqualFunc(got, test.want, time.Time.Equal) {
				t.Fatalf("Archived() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestArchivedReadsAChangedDesktopRecordAgain(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	appFolder := filepath.Join(home, desktopSessionsDir, "account", "organization")
	record := filepath.Join(appFolder, "local_k.json")
	first := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	second := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	session := []StoppedSession{{Key: archivedKey, ConversationID: "", Folder: "/p"}}
	driver := New(home)

	err := os.MkdirAll(appFolder, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(record, []byte(`{"sessionId":"local_k","isArchived":true,"archiveSetAtMs":`+
		strconv.FormatInt(first.UnixMilli(), 10)+`}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Chtimes(record, first, first)
	if err != nil {
		t.Fatal(err)
	}

	before := driver.Archived(t.Context(), session)

	err = os.WriteFile(record, []byte(`{"sessionId":"local_k","isArchived":false,"archiveSetAtMs":`+
		strconv.FormatInt(second.UnixMilli(), 10)+`}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	after := driver.Archived(t.Context(), session)

	if !before[archivedKey].Equal(first) || len(after) != 0 {
		t.Fatalf("Archived() = %v, then %v, want the archive and then none", before, after)
	}
}

func TestArchivedGivesNoArchiveForASessionThatIsInUse(t *testing.T) {
	t.Parallel()

	archivedAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	before := archivedAt.Add(-time.Minute).Format(time.RFC3339Nano)
	after := archivedAt.Add(time.Minute).Format(time.RFC3339Nano)
	answer := `{"type":"assistant","timestamp":"` + after +
		`","message":{"model":"claude-opus-4"}}` + "\n"
	prompt := `{"type":"user","timestamp":"` + after + `","message":{"content":"go on"}}` + "\n"
	archived := map[string]time.Time{archivedKey: archivedAt}
	none := map[string]time.Time{}

	tests := []struct {
		name         string
		conversation string
		liveRecord   string
		want         map[string]time.Time
	}{
		{
			name: "a live process has the key", conversation: "",
			liveRecord: `{"sessionId":"conv-2","hostSessionId":"local_k"}`, want: none,
		},
		{
			name: "a live process has the conversation", conversation: "",
			liveRecord: `{"sessionId":"conv-1"}`, want: none,
		},
		{
			name: "a live process of another session", conversation: "",
			liveRecord: `{"sessionId":"conv-2"}`, want: archived,
		},
		{
			name: "a prompt with an answer after the archive", conversation: prompt + answer,
			liveRecord: "", want: none,
		},
		{
			name: "a prompt in parts with an answer after the archive",
			conversation: `{"type":"user","timestamp":"` + after +
				`","message":{"content":[{"type":"text","text":"go on"}]}}` + "\n" + answer,
			liveRecord: "", want: none,
		},
		{
			name: "the exit of the terminal after the archive",
			conversation: `{"type":"user","timestamp":"` + after +
				`","message":{"content":"<command-name>/exit</command-name>"}}` + "\n" +
				`{"type":"assistant","timestamp":"` + after +
				`","message":{"model":"<synthetic>"}}` + "\n",
			liveRecord: "", want: archived,
		},
		{
			name: "a running turn that ends after the archive",
			conversation: `{"type":"user","timestamp":"` + before + `","message":{"content":"go"}}` + "\n" +
				`{"type":"user","timestamp":"` + after +
				`","message":{"content":[{"type":"tool_result"}]}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a loaded skill in a turn that runs after the archive",
			conversation: `{"type":"user","timestamp":"` + before + `","message":{"content":"go"}}` + "\n" +
				`{"type":"user","timestamp":"` + after +
				`","message":{"content":[{"type":"tool_result"}]}}` + "\n" +
				`{"type":"user","isMeta":true,"timestamp":"` + after +
				`","message":{"content":[{"type":"text","text":"skill"}]}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a compaction in a turn that runs after the archive",
			conversation: `{"type":"user","timestamp":"` + before + `","message":{"content":"go"}}` + "\n" +
				`{"type":"user","isCompactSummary":true,"timestamp":"` + after +
				`","message":{"content":"summary"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a prompt queued into a running turn after the archive",
			conversation: `{"type":"user","timestamp":"` + before + `","message":{"content":"go"}}` + "\n" +
				`{"type":"attachment","timestamp":"` + after +
				`","attachment":{"type":"queued_command","commandMode":"prompt",` +
				`"origin":{"kind":"human"},"prompt":"and this"}}` + "\n" + answer,
			liveRecord: "", want: none,
		},
		{
			name: "a task notification queued into a running turn after the archive",
			conversation: `{"type":"attachment","timestamp":"` + after +
				`","attachment":{"type":"queued_command","commandMode":"task-notification",` +
				`"origin":{"kind":"task-notification"},"prompt":"<task-notification>"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a message of another session queued after the archive",
			conversation: `{"type":"attachment","timestamp":"` + after +
				`","attachment":{"type":"queued_command","commandMode":"prompt","isMeta":true,` +
				`"origin":{"kind":"peer"},"prompt":"done"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "the end of a background task after the archive",
			conversation: `{"type":"user","timestamp":"` + before + `","message":{"content":"go"}}` + "\n" +
				`{"type":"user","origin":{"kind":"task-notification"},"timestamp":"` + after +
				`","message":{"content":"done"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "the end of a background task without an origin after the archive",
			conversation: `{"type":"user","timestamp":"` + after +
				`","message":{"content":"<task-notification>\\n</task-notification>"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a message from Telegram with an answer after the archive",
			conversation: `{"type":"user","origin":{"kind":"plugin"},"timestamp":"` + after +
				`","message":{"content":"go on"}}` + "\n" + answer,
			liveRecord: "", want: none,
		},
		{
			name: "a prompt and an answer of a subagent after the archive",
			conversation: `{"type":"user","isSidechain":true,"timestamp":"` + after +
				`","message":{"content":"look"}}` + "\n" + answer,
			liveRecord: "", want: archived,
		},
		{
			name:         "a long conversation that is all newer than the archive",
			conversation: strings.Repeat(answer, conversationTail/len(answer)+2),
			liveRecord:   "", want: none,
		},
		{
			name: "a long conversation that starts before the archive",
			conversation: strings.Repeat(`{"type":"assistant","timestamp":"`+before+`"}`+"\n",
				conversationTail/len(answer)*2) + answer,
			liveRecord: "", want: archived,
		},
		{
			name: "a last line longer than the tail after an answered prompt",
			conversation: prompt + answer + `{"type":"user","timestamp":"` + after +
				`","message":{"content":[{"type":"tool_result","content":"` +
				strings.Repeat("x", conversationTail) + `"}]}}` + "\n",
			liveRecord: "", want: none,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			project := filepath.Join(home, ".claude", "projects", "-p")
			markFolder := filepath.Join(project, archivedConversation)
			liveFolder := filepath.Join(home, ".claude", "sessions")
			mark := `{"archived":true,"at":"` + archivedAt.Format(time.RFC3339Nano) + `"}`

			err := os.MkdirAll(markFolder, 0o700)
			if err != nil {
				t.Fatal(err)
			}

			err = os.MkdirAll(liveFolder, 0o700)
			if err != nil {
				t.Fatal(err)
			}

			err = os.WriteFile(filepath.Join(markFolder, "archived.json"), []byte(mark), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			if test.conversation != "" {
				file := filepath.Join(project, archivedConversation+".jsonl")

				err = os.WriteFile(file, []byte(test.conversation), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			if test.liveRecord != "" {
				file := filepath.Join(liveFolder, strconv.Itoa(os.Getpid())+".json")

				err = os.WriteFile(file, []byte(test.liveRecord), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			got := New(home).Archived(t.Context(), []StoppedSession{
				{Key: archivedKey, ConversationID: archivedConversation, Folder: "/p"},
			})

			if !maps.EqualFunc(got, test.want, time.Time.Equal) {
				t.Fatalf("Archived() = %v, want %v", got, test.want)
			}
		})
	}
}
