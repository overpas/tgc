package reconcile

import (
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

const alphaFolder = "/work/alpha"

func TestAgeTextUsesMinutesThenHoursThenDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		age  time.Duration
		want string
	}{
		{age: 30 * time.Second, want: "0 min"},
		{age: 3 * time.Minute, want: "3 min"},
		{age: 59 * time.Minute, want: "59 min"},
		{age: 2*time.Hour + 20*time.Minute, want: "2 h"},
		{age: 23 * time.Hour, want: "23 h"},
		{age: 50 * time.Hour, want: "2 d"},
	}

	for _, test := range tests {
		got := ageText(test.age)

		if got != test.want {
			t.Fatalf("ageText(%v) = %q, want %q", test.age, got, test.want)
		}
	}
}

func TestListTextGroupsProjectsAndOrdersSessions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	hour := time.Hour

	lines := []sessionLine{
		{
			folder: alphaFolder, name: "Old idea", link: "https://t.me/c/1/2", state: statePaused,
			changed: time.Time{}, started: now.Add(-5 * hour), ended: time.Time{},
		},
		{
			folder: "/work/beta", name: "Fix the login [bug]", link: "https://t.me/c/3/4",
			state: stateWorking, changed: now.Add(-1 * time.Minute), started: now.Add(-1 * hour),
			ended: time.Time{},
		},
		{
			folder: alphaFolder, name: "Try the spike", link: "https://t.me/c/1/5", state: stateEnded,
			changed: time.Time{}, started: now.Add(-9 * hour), ended: now.Add(-2 * hour),
		},
		{
			folder: alphaFolder, name: "Write the roadmap", link: "https://t.me/c/1/6",
			state: stateReady, changed: now.Add(-20 * time.Minute), started: now.Add(-4 * hour),
			ended: time.Time{},
		},
		{
			folder: alphaFolder, name: "Add tests", link: "https://t.me/c/1/7", state: stateWaits,
			changed: now.Add(-2 * time.Minute), started: now.Add(-3 * hour), ended: time.Time{},
		},
	}

	got := listText(lines, now, 14, true)

	want := "**beta**\n" +
		"[Fix the login \\[bug\\]](https://t.me/c/3/4) · Working · 1 min\n\n" +
		"**alpha**\n" +
		"[Add tests](https://t.me/c/1/7) · Waits for you\n" +
		"[Write the roadmap](https://t.me/c/1/6) · Ready · 20 min\n" +
		"[Old idea](https://t.me/c/1/2) · Paused\n" +
		"[Try the spike](https://t.me/c/1/5) · Ended · deleted on 24 Dec"

	if got != want {
		t.Fatalf("listText() =\n%s\nwant\n%s", got, want)
	}
}

func TestListTextOfOneProjectHasNoProjectNameAndEndedHasNoDayWithNever(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	lines := []sessionLine{
		{
			folder: alphaFolder, name: "Try the spike", link: "https://t.me/c/1/5", state: stateEnded,
			changed: time.Time{}, started: now.Add(-9 * time.Hour), ended: now.Add(-2 * time.Hour),
		},
	}

	got := listText(lines, now, 0, false)

	if want := "[Try the spike](https://t.me/c/1/5) · Ended"; got != want {
		t.Fatalf("listText() = %q, want %q", got, want)
	}
}

func TestListTextWithNoSessionsSaysSo(t *testing.T) {
	t.Parallel()

	got := listText(nil, time.Now(), 14, true)

	if got != "No sessions. Send /new to start one." {
		t.Fatalf("listText() = %q", got)
	}
}

func TestDueForDeletionNeedsAnEndedSessionPastItsKeepTime(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		status   store.SessionStatus
		now      time.Time
		keepDays int
		want     bool
	}{
		{"before the day", store.StatusEnded, ended.AddDate(0, 0, 13), 14, false},
		{"at the day", store.StatusEnded, ended.AddDate(0, 0, 14), 14, true},
		{"never", store.StatusEnded, ended.AddDate(0, 0, 400), 0, false},
		{"paused never counts down", store.StatusPaused, ended.AddDate(0, 0, 400), 14, false},
		{"open never counts down", store.StatusOpen, ended.AddDate(0, 0, 400), 14, false},
	}

	for _, test := range tests {
		found := store.Session{
			ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n", Status: test.status,
			StartedAt: ended, EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: false,
		}

		got := dueForDeletion(found, test.now, test.keepDays)

		if got != test.want {
			t.Fatalf("%s: dueForDeletion() = %v, want %v", test.name, got, test.want)
		}
	}
}
