package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	albumWait            = 1500 * time.Millisecond
	downloadLimit        = 20 << 20
	downloadLimitName    = "20 MB"
	fileLinePrefix       = "[File from Telegram: "
	fileLineSuffix       = "]"
	voiceText            = "Voice messages do not reach the session yet."
	onlyTextAndFilesText = "Only text and files reach the session."
)

type fileTopic struct {
	group      []bot.Message
	album      string
	parts      int
	collecting bool
	timer      *time.Timer
	later      []bot.Message
}

type fileTracker struct {
	topics map[topicKey]*fileTopic
}

func newFileTracker() fileTracker {
	return fileTracker{topics: map[topicKey]*fileTopic{}}
}

type fileTarget struct {
	folder string
	owner  string
}

type fileItem struct {
	attachment bot.Attachment
	name       string
}

func fileOwner(found store.Session) string {
	if found.Desk && found.ConversationID != "" {
		return found.ConversationID
	}

	return found.ID
}

func (l *loop) absorbFiles(ctx context.Context, message bot.Message) bool {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	work := l.files.topics[topic]

	if work == nil {
		if len(message.Attachments) == 0 || !l.inSessionGroup(message) {
			return false
		}

		work = &fileTopic{
			group: []bot.Message{message}, album: message.AlbumID, parts: 0, collecting: false,
			timer: nil, later: nil,
		}
		l.files.topics[topic] = work

		if message.AlbumID == "" {
			l.processFiles(ctx, topic, work)
		} else {
			work.collecting = true

			l.armAlbum(ctx, topic, work)
		}

		return true
	}

	if work.collecting && message.AlbumID == work.album && len(message.Attachments) > 0 {
		work.group = append(work.group, message)

		l.armAlbum(ctx, topic, work)

		return true
	}

	work.later = append(work.later, message)

	return true
}

func (l *loop) inSessionGroup(message bot.Message) bool {
	return message.ChatID != l.mainChat() && message.ThreadID != 0 &&
		slices.Contains(l.groupChats(), message.ChatID)
}

func (l *loop) armAlbum(ctx context.Context, topic topicKey, work *fileTopic) {
	if work.timer != nil {
		work.timer.Stop()
	}

	work.parts++

	seen := work.parts

	work.timer = time.AfterFunc(l.albumWait, func() {
		l.post(func() {
			if l.files.topics[topic] == work && work.collecting && work.parts == seen {
				l.processFiles(ctx, topic, work)
			}
		})
	})
}

func (l *loop) processFiles(ctx context.Context, topic topicKey, work *fileTopic) {
	work.collecting = false

	items := planFiles(work.group)

	refusal := refusalOf(items)
	if refusal != "" {
		l.sendNotice(topic, refusal)
		l.finishFiles(ctx, topic, work)

		return
	}

	target, found := l.fileTarget(topic)
	if !found {
		l.sendNotice(topic, notRunningText)
		l.finishFiles(ctx, topic, work)

		return
	}

	downloading, cancel := l.workContext(ctx)

	l.forwarders.Go(func() {
		defer cancel()

		paths, failure := l.saveFiles(downloading, target, items)

		l.post(func() { l.deliverFiles(ctx, topic, work, paths, failure) })
	})
}

func (l *loop) workContext(ctx context.Context) (context.Context, context.CancelFunc) {
	work, cancel := context.WithCancel(ctx)

	l.forwarders.Go(func() {
		select {
		case <-l.quit:
			cancel()
		case <-work.Done():
		}
	})

	return work, cancel
}

func (l *loop) fileTarget(topic topicKey) (fileTarget, bool) {
	live := l.live[topic]

	var found *store.Session

	if live != nil {
		found = l.record(live.id)
	} else {
		found = l.recordAt(topic)
	}

	if found == nil {
		return fileTarget{folder: "", owner: ""}, false
	}

	takes := live != nil || found.Desk || found.Status == store.StatusEnded ||
		found.Status == store.StatusPaused

	return fileTarget{folder: runFolder(*found), owner: fileOwner(*found)}, takes
}

func planFiles(group []bot.Message) []fileItem {
	var items []fileItem

	for _, message := range group {
		for _, attachment := range message.Attachments {
			items = append(items, fileItem{
				attachment: attachment, name: nameOfFile(attachment, message.ID),
			})
		}
	}

	return items
}

func nameOfFile(attachment bot.Attachment, messageID int64) string {
	name := store.CleanFileName(attachment.Name)
	if name != "" {
		return name
	}

	number := strconv.FormatInt(messageID, 10)

	if attachment.Kind == bot.AttachmentPhoto {
		return "photo-" + number + ".jpg"
	}

	extension := ""

	mediaType, _, err := mime.ParseMediaType(attachment.MIME)
	if err == nil {
		extensions, _ := mime.ExtensionsByType(mediaType)
		if len(extensions) > 0 {
			extension = extensions[0]
		}
	}

	return kindName(attachment.Kind) + "-" + number + extension
}

func kindName(kind bot.AttachmentKind) string {
	switch kind {
	case bot.AttachmentPhoto:
		return "photo"
	case bot.AttachmentVideo:
		return "video"
	case bot.AttachmentAudio:
		return "audio"
	case bot.AttachmentAnimation:
		return "animation"
	case bot.AttachmentVoice:
		return "voice"
	case bot.AttachmentDocument:
	}

	return "document"
}

func refusalOf(items []fileItem) string {
	if slices.ContainsFunc(items, func(item fileItem) bool {
		return item.attachment.Kind == bot.AttachmentVoice
	}) {
		return voiceText
	}

	for _, item := range items {
		if item.attachment.Size > downloadLimit {
			return tooLargeText(item.name)
		}
	}

	return ""
}

func tooLargeText(name string) string {
	return "The file " + name + " is larger than " + downloadLimitName +
		", the limit for files from Telegram. The message did not reach the session."
}

func failedFileText(name string, reason error) string {
	return "The file " + name + " did not reach the session: " + reason.Error() + "."
}

func (l *loop) saveFiles(
	ctx context.Context, target fileTarget, items []fileItem,
) ([]string, string) {
	paths := make([]string, 0, len(items))

	for _, item := range items {
		var downloadErr error

		path, err := store.SaveFile(
			target.folder, target.owner, item.name, func(destination io.Writer) error {
				downloadErr = l.options.Bot.Download(
					ctx, item.attachment.FileID, downloadLimit, destination,
				)
				if downloadErr != nil {
					return fmt.Errorf("download the file: %w", downloadErr)
				}

				return nil
			},
		)
		if err != nil {
			if downloadErr != nil {
				err = downloadErr
			}

			for _, saved := range paths {
				_ = os.Remove(saved)
			}

			if errors.Is(err, bot.ErrFileTooLarge) {
				return nil, tooLargeText(item.name)
			}

			return nil, failedFileText(item.name, err)
		}

		paths = append(paths, path)
	}

	return paths, ""
}

func (l *loop) deliverFiles(
	ctx context.Context, topic topicKey, work *fileTopic, paths []string, failure string,
) {
	if failure != "" {
		l.sendNotice(topic, failure)
		l.finishFiles(ctx, topic, work)

		return
	}

	first := work.group[0]

	var captions []string

	for _, message := range work.group {
		if strings.TrimSpace(message.Caption) != "" {
			captions = append(captions, strings.TrimSpace(message.Caption))
		}
	}

	l.routeMessage(ctx, bot.Message{
		ID: first.ID, ChatID: first.ChatID, ThreadID: first.ThreadID,
		Text: filePrompt(strings.Join(captions, "\n"), paths), Caption: "", AlbumID: "",
		Attachments: nil,
	})
	l.finishFiles(ctx, topic, work)
}

func (l *loop) finishFiles(ctx context.Context, topic topicKey, work *fileTopic) {
	delete(l.files.topics, topic)

	for _, message := range work.later {
		l.admit(ctx, message)
	}
}

func filePrompt(caption string, paths []string) string {
	lines := make([]string, 0, len(paths))
	for _, path := range paths {
		lines = append(lines, fileLinePrefix+path+fileLineSuffix)
	}

	files := strings.Join(lines, "\n")

	switch {
	case caption == "":
		return files
	case strings.HasPrefix(caption, "/"):
		return files + "\n" + caption
	}

	return caption + "\n" + files
}

func fileLinePath(line string) (string, bool) {
	if !strings.HasPrefix(line, fileLinePrefix) || !strings.HasSuffix(line, fileLineSuffix) {
		return "", false
	}

	return strings.TrimSuffix(strings.TrimPrefix(line, fileLinePrefix), fileLineSuffix), true
}
