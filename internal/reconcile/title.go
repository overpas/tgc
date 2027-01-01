package reconcile

import (
	"path/filepath"
	"strings"

	"github.com/overpas/tgc/internal/bot"
)

const (
	firstWordsLimit   = 40
	topicNameLimit    = 128
	titleRequestLimit = 2000
)

func (l *loop) requestTitle(live *liveSession, prompt sessionPrompt) {
	found := l.recordAt(live.key)
	if !l.settings.inUse.ReadableTitles || found != nil && found.OwnerNamed {
		return
	}

	words, _ := splitPrompt(prompt.ownText)

	text := strings.TrimSpace(words)
	if text == "" {
		return
	}

	err := live.session.RequestTitle(truncate(text, titleRequestLimit))
	if err != nil {
		l.reportf("Cannot ask for a title: %v", err)
	}
}

func (l *loop) takesNameFromPrompt(sessionID string) bool {
	found := l.record(sessionID)

	return found == nil || !found.FreshConversation ||
		found.TopicName == "" || found.TopicName == newSessionTitle
}

func (l *loop) applyTitle(live *liveSession, title string) {
	name := cleanTopicName(title)
	if name != "" {
		l.setTopicName(live.key, name)
	}
}

func (l *loop) applyFirstWords(live *liveSession, text string) {
	name := nameFromPrompt(text)
	if name == "" {
		return
	}

	l.setTopicName(live.key, name)
}

func (l *loop) setTopicName(topic topicKey, name string) {
	if found := l.recordAt(topic); found != nil && found.OwnerNamed {
		if found.TopicName == "" {
			found.TopicName = name

			l.saveState()
		}

		return
	}

	l.queueRename(topic, name)
}

func (l *loop) queueRename(topic topicKey, name string) {
	err := l.sends.RenameTopic(topic.chatID, topic.threadID, name, func(err error) {
		if err != nil {
			return
		}

		l.post(func() { l.finishRename(topic, name) })
	})
	if err != nil {
		l.reportf("Cannot rename the topic: %v", err)

		return
	}

	if l.recordAt(topic) != nil {
		l.renamedByTgc[topic] = true
	}
}

func (l *loop) finishRename(topic topicKey, name string) {
	found := l.recordAt(topic)
	if found == nil {
		return
	}

	switch {
	case !found.OwnerNamed:
		found.TopicName = name

		l.saveState()
	case found.TopicName != name:
		l.queueRename(topic, found.TopicName)
	}
}

func (l *loop) keepOwnerName(rename bot.TopicRename) {
	topic := topicKey{chatID: rename.ChatID, threadID: rename.ThreadID}

	found := l.recordAt(topic)
	if found == nil {
		return
	}

	found.TopicName = rename.Name
	found.OwnerNamed = true

	l.saveState()

	if l.renamedByTgc[topic] {
		l.queueRename(topic, rename.Name)
	}
}

func truncate(text string, limit int) string {
	runes := []rune(text)

	return string(runes[:min(len(runes), limit)])
}

func nameFromPrompt(text string) string {
	words, firstFile := splitPrompt(text)

	name := truncate(strings.Join(strings.Fields(words), " "), firstWordsLimit)
	if name == "" {
		name = truncate(firstFile, firstWordsLimit)
	}

	return name
}

func splitPrompt(text string) (string, string) {
	var (
		caption []string
		first   string
	)

	for line := range strings.SplitSeq(text, "\n") {
		path, isFile := strings.CutPrefix(line, fileLinePrefix)
		path, closed := strings.CutSuffix(path, fileLineSuffix)

		if !isFile || !closed {
			caption = append(caption, line)

			continue
		}

		if first == "" {
			first = filepath.Base(path)
		}
	}

	return strings.Join(caption, "\n"), first
}

func cleanTopicName(text string) string {
	return truncate(strings.Join(strings.Fields(text), " "), topicNameLimit)
}
