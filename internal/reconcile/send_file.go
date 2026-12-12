package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	noTopicText     = "This session has no Telegram topic, so the file was not sent."
	uploadLimit     = 50 << 20
	uploadLimitName = "50 MB"
	photoLimit      = 10 << 20
	queueClosedText = "tgc stops, so the file was not sent."
	sendDeadline    = 15 * time.Minute
)

func (l *loop) handleFileRequest(request attached.FileRequest) {
	topic, found := l.targetOfSession(request.SessionID)
	if found == nil {
		request.Reply(noTopicText)

		return
	}

	path := request.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(found.RunFolder(), path)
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
				request.Reply(notSentText(name, sendErr))

				return
			}

			request.Reply(sentText(name))
		},
	)
	if err != nil {
		request.Reply(queueClosedText)
	}
}

func sentText(name string) string {
	return "Sent " + name + " to the Telegram topic."
}

func notSentText(name string, reason error) string {
	return "The file " + name + " was not sent: " + reason.Error() + "."
}

func missingFileText(path string) string {
	return "The file " + path + " does not exist or cannot be read."
}

func folderNotFileText(path string) string {
	return path + " is a folder, not a file."
}

func notRegularFileText(path string) string {
	return path + " is not a regular file."
}

func tooLargeUploadText(name string) string {
	return "The file " + name + " is larger than " + uploadLimitName +
		", the limit for files that tgc sends."
}

func (l *loop) targetOfSession(sessionID string) (topicKey, *store.Session) {
	for _, live := range l.live {
		if live.id == sessionID {
			return live.key, l.record(live.id)
		}
	}

	for key, desk := range l.desks.sessions {
		found := l.record(key)
		if found != nil && (key == sessionID || found.ConversationID == sessionID) {
			return desk.topic, found
		}
	}

	return topicKey{chatID: 0, threadID: 0}, nil
}

func checkUpload(path string) (int64, string) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, missingFileText(path)
	}

	switch {
	case info.IsDir():
		return 0, folderNotFileText(path)
	case !info.Mode().IsRegular():
		return 0, notRegularFileText(path)
	case info.Size() > uploadLimit:
		return 0, tooLargeUploadText(filepath.Base(path))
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
