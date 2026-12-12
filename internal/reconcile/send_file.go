package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/session/attached"
)

const (
	noTopicText      = "This session has no Telegram topic, so the file was not sent."
	uploadLimit      = 50 << 20
	uploadLimitName  = "50 MB"
	photoLimit       = 10 << 20
	queueClosedText  = "tgc stops, so the file was not sent."
	sentTextSuffix   = " to the Telegram topic."
	notSentTextInfix = " was not sent: "
	sendDeadline     = 15 * time.Minute
)

func (l *loop) handleFileRequest(request attached.FileRequest) {
	topic, folder, found := l.topicOfSession(request.SessionID)
	if !found {
		request.Reply(noTopicText)

		return
	}

	path := request.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}

	size, refusal := checkUpload(path)
	if refusal != "" {
		request.Reply(refusal)

		return
	}

	name := filepath.Base(path)

	err := l.sends.SendFile(
		topic.chatID, topic.threadID, path, request.Caption, isPhoto(path, size, request.AsFile),
		time.Now().Add(sendDeadline),
		func(sendErr error) {
			if sendErr != nil {
				request.Reply("The file " + name + notSentTextInfix + sendErr.Error() + ".")

				return
			}

			request.Reply("Sent " + name + sentTextSuffix)
		},
	)
	if err != nil {
		request.Reply(queueClosedText)
	}
}

func (l *loop) topicOfSession(sessionID string) (topicKey, string, bool) {
	for _, live := range l.live {
		if live.id == sessionID {
			return live.key, l.folderOf(live.id), true
		}
	}

	for key, desk := range l.desks.sessions {
		found := l.record(key)
		if found != nil && (key == sessionID || found.ConversationID == sessionID) {
			return desk.topic, found.RunFolder(), true
		}
	}

	return topicKey{chatID: 0, threadID: 0}, "", false
}

func (l *loop) folderOf(sessionID string) string {
	found := l.record(sessionID)
	if found == nil {
		return ""
	}

	return found.RunFolder()
}

func checkUpload(path string) (int64, string) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, "The file " + path + " does not exist or cannot be read."
	}

	switch {
	case info.IsDir():
		return 0, path + " is a folder, not a file."
	case !info.Mode().IsRegular():
		return 0, path + " is not a regular file."
	case info.Size() > uploadLimit:
		return 0, "The file " + filepath.Base(path) + " is larger than " + uploadLimitName +
			", the limit for files that tgc sends."
	}

	return info.Size(), ""
}

func isPhoto(path string, size int64, asFile bool) bool {
	if asFile || size > photoLimit {
		return false
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}

	return false
}
