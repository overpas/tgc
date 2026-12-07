package reconcile

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	noSessionsText = "No sessions. Send /new to start one."
	stateWorking   = "Working"
	stateWaits     = "Waits for you"
	stateReady     = "Ready"
	statePaused    = "Paused"
	stateEnded     = "Ended"
	separator      = " · "
	minutesPerHour = 60
	hoursPerDay    = 24
)

type sessionLine struct {
	folder  string
	name    string
	link    string
	state   string
	changed time.Time
	started time.Time
	ended   time.Time
}

func (s sessionLine) latest() time.Time {
	return slices.MaxFunc([]time.Time{s.changed, s.started, s.ended}, time.Time.Compare)
}

func escapeMarkdown(text string) string {
	var out strings.Builder

	for _, char := range text {
		if strings.ContainsRune("\\`*_~[]", char) {
			out.WriteRune('\\')
		}

		out.WriteRune(char)
	}

	return out.String()
}

func ageText(age time.Duration) string {
	minutes := max(int(age.Minutes()), 0)

	switch {
	case minutes < minutesPerHour:
		return strconv.Itoa(minutes) + " min"
	case minutes < minutesPerHour*hoursPerDay:
		return strconv.Itoa(minutes/minutesPerHour) + " h"
	}

	return strconv.Itoa(minutes/(minutesPerHour*hoursPerDay)) + " d"
}

func (s sessionLine) text(now time.Time, keepDays int) string {
	line := "[" + escapeMarkdown(s.name) + "](" + s.link + ")" + separator + s.state

	switch s.state {
	case stateWorking, stateReady:
		line += separator + ageText(now.Sub(s.changed))
	case stateEnded:
		if keepDays > 0 {
			line += separator + "deleted on " + deletionTime(s.ended, keepDays).Format(dayFormat)
		}
	}

	return line
}

func orderLines(lines []sessionLine) {
	slices.SortStableFunc(lines, func(first, second sessionLine) int {
		firstEnded, secondEnded := first.state == stateEnded, second.state == stateEnded

		switch {
		case firstEnded != secondEnded && firstEnded:
			return 1
		case firstEnded != secondEnded:
			return -1
		case firstEnded:
			return second.ended.Compare(first.ended)
		}

		return second.started.Compare(first.started)
	})
}

func listText(lines []sessionLine, now time.Time, keepDays int, withProjects bool) string {
	if len(lines) == 0 {
		return noSessionsText
	}

	byFolder := map[string][]sessionLine{}
	latest := map[string]time.Time{}
	folders := make([]string, 0)

	for _, line := range lines {
		if _, seen := byFolder[line.folder]; !seen {
			folders = append(folders, line.folder)
		}

		byFolder[line.folder] = append(byFolder[line.folder], line)
		latest[line.folder] = slices.MaxFunc(
			[]time.Time{latest[line.folder], line.latest()}, time.Time.Compare,
		)
	}

	slices.SortStableFunc(folders, func(first, second string) int {
		return latest[second].Compare(latest[first])
	})

	blocks := make([]string, 0, len(folders))

	for _, folder := range folders {
		group := byFolder[folder]
		orderLines(group)

		texts := make([]string, 0, len(group)+1)
		if withProjects {
			texts = append(texts, "**"+escapeMarkdown(filepath.Base(folder))+"**")
		}

		for _, line := range group {
			texts = append(texts, line.text(now, keepDays))
		}

		blocks = append(blocks, strings.Join(texts, "\n"))
	}

	return strings.Join(blocks, "\n\n")
}

func (l *loop) stateOf(found store.Session) (string, time.Time) {
	switch found.Status {
	case store.StatusPaused:
		return statePaused, time.Time{}
	case store.StatusEnded:
		return stateEnded, time.Time{}
	case store.StatusOpen:
	}

	live := l.live[topicKey{chatID: found.ChatID, threadID: found.ThreadID}]
	if live == nil {
		return statePaused, time.Time{}
	}

	if l.waitsFor(live) {
		return stateWaits, live.changed
	}

	if live.busy {
		return stateWorking, live.changed
	}

	return stateReady, live.changed
}

func (l *loop) waitsFor(live *liveSession) bool {
	for _, request := range l.pending {
		if request.live == live {
			return true
		}
	}

	for _, asked := range l.questions {
		if asked.live == live {
			return true
		}
	}

	for _, asked := range l.plans {
		if asked.live == live {
			return true
		}
	}

	return false
}

func (l *loop) showList(reply replyTarget, folder string) {
	lines := make([]sessionLine, 0, len(l.state.Sessions))

	for _, found := range l.state.Sessions {
		if folder != "" && found.Folder != folder {
			continue
		}

		state, changed := l.stateOf(found)

		lines = append(lines, sessionLine{
			folder: found.Folder, name: found.TopicName, link: topicLink(found.ChatID, found.ThreadID),
			state: state, changed: changed, started: found.StartedAt, ended: found.EndedAt,
		})
	}

	text := listText(lines, time.Now(), l.options.Settings.KeepDays, folder == "")
	if len(lines) == 0 {
		l.send(reply.chatID, reply.threadID, text)

		return
	}

	l.sendAnswerText(reply, text)
}

func (l *loop) sendAnswerText(reply replyTarget, text string) {
	_, err := l.sends.Send(bot.Outgoing{
		ChatID: reply.chatID, ThreadID: reply.threadID, Text: text, Markdown: true, Urgent: false,
		Rows: nil,
	})
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}
}
