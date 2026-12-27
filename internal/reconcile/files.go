package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/store"
)

const (
	albumWait         = 1500 * time.Millisecond
	downloadLimit     = 20 << 20
	downloadLimitName = "20 MB"
	fileLinePrefix    = "[File from Telegram: "
	fileLineSuffix    = "]"
)

type fileTopic struct {
	group      []bot.Message
	album      string
	collecting bool
	timer      *time.Timer
	cancel     context.CancelFunc
	later      []bot.Message
}

type fileTracker struct {
	topics       map[topicKey]*fileTopic
	admitting    map[topicKey]int
	topicFolders map[string][]string
}

func newFileTracker() fileTracker {
	return fileTracker{
		topics: map[topicKey]*fileTopic{}, admitting: map[topicKey]int{},
		topicFolders: map[string][]string{},
	}
}

func (t *fileTracker) holds(topic topicKey) bool {
	_, onItsWay := t.topics[topic]

	return onItsWay || t.admitting[topic] > 0
}

func (t *fileTracker) remember(sessionID string, paths []string) {
	for _, path := range paths {
		directory := filepath.Dir(path)

		if !slices.Contains(t.topicFolders[sessionID], directory) {
			t.topicFolders[sessionID] = append(t.topicFolders[sessionID], directory)
		}
	}
}

func (t *fileTracker) take(sessionID string) []string {
	topicFolders := t.topicFolders[sessionID]

	delete(t.topicFolders, sessionID)

	return topicFolders
}

func (t *fileTracker) move(oldID, newID string) {
	if topicFolders, has := t.topicFolders[oldID]; has {
		t.topicFolders[newID] = slices.Concat(t.topicFolders[newID], topicFolders)

		delete(t.topicFolders, oldID)
	}
}

func (t *fileTracker) stop() {
	for _, work := range t.topics {
		if work.timer != nil {
			work.timer.Stop()
		}

		if work.cancel != nil {
			work.cancel()
		}
	}
}

type fileItem struct {
	attachment bot.Attachment
	name       string
}

func (l *loop) absorbFiles(ctx context.Context, message bot.Message) bool {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	work := l.files.topics[topic]

	if work == nil {
		_, empty := l.emptyTopicFolder(topic)
		startable := empty && message.TopicMessage

		if len(message.Attachments) == 0 || !startable && !l.hasSession(topic) {
			return false
		}

		work = &fileTopic{
			group: []bot.Message{message}, album: message.AlbumID, collecting: false,
			timer: nil, cancel: nil, later: nil,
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

func (l *loop) armAlbum(ctx context.Context, topic topicKey, work *fileTopic) {
	if work.timer != nil {
		work.timer.Stop()
	}

	seen := len(work.group)

	work.timer = time.AfterFunc(l.albumWait, func() {
		l.post(func() {
			if l.files.topics[topic] == work && work.collecting && len(work.group) == seen {
				l.processFiles(ctx, topic, work)
			}
		})
	})
}

func (l *loop) processFiles(ctx context.Context, topic topicKey, work *fileTopic) {
	work.collecting = false
	voice := isVoiceMessage(work.group)

	if voice && !l.speechOn() {
		l.sendNotice(topic, voiceOffText)
		l.finishFiles(ctx, topic, work)

		return
	}

	items := planFiles(work.group)

	refusal := refusalOf(items)
	if refusal != "" {
		l.sendNotice(topic, refusal)
		l.finishFiles(ctx, topic, work)

		return
	}

	first := work.group[0]

	route := l.startingRoute(ctx, first)
	if route.deliver == nil {
		l.refuse(topic, route)
		l.finishFiles(ctx, topic, work)

		return
	}

	fetching, cancel := context.WithCancel(ctx)
	work.cancel = cancel

	l.mediaWork.Go(func() {
		defer cancel()

		if voice {
			transcript, failure := l.listen(fetching, items[0])
			if l.stopping(ctx) {
				return
			}

			l.post(func() { l.deliverVoice(ctx, topic, work, transcript, failure) })

			return
		}

		paths, failure := l.saveFiles(fetching, route.session, items)

		l.post(func() { l.deliverFiles(ctx, topic, work, paths, failure) })
	})
}

func (l *loop) startingRoute(ctx context.Context, message bot.Message) promptRoute {
	route := l.promptRoute(ctx, message)
	if route.kind != routeEmpty {
		return route
	}

	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	if l.startInTopic(ctx, route.folder, topic, message.TopicName, causeMessage) == nil {
		route.refusal = ""

		return route
	}

	return l.promptRoute(ctx, message)
}

func (l *loop) deliverFetched(
	ctx context.Context, topic topicKey, work *fileTopic, failure string,
	discard func(), hand func(route promptRoute),
) {
	defer l.finishFiles(ctx, topic, work)

	if failure != "" {
		l.sendNotice(topic, failure)

		return
	}

	route := l.promptRoute(ctx, work.group[0])
	if route.deliver == nil {
		discard()
		l.refuse(topic, route)

		return
	}

	hand(route)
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
	name := received.CleanName(attachment.Name)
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

	return attachment.Kind.String() + "-" + number + extension
}

func refusalOf(items []fileItem) string {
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
	ctx context.Context, session store.Session, items []fileItem,
) ([]string, string) {
	paths := make([]string, 0, len(items))

	for _, item := range items {
		var downloadErr error

		path, err := received.Save(
			session, item.name, func(destination io.Writer) error {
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

			received.Discard(paths)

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
	l.deliverFetched(
		ctx, topic, work, failure,
		func() { received.Discard(paths) },
		func(route promptRoute) { l.handFiles(route, work.group, paths) },
	)
}

func (l *loop) handFiles(route promptRoute, group []bot.Message, paths []string) {
	var captions []string

	for _, message := range group {
		if strings.TrimSpace(message.Caption) != "" {
			captions = append(captions, strings.TrimSpace(message.Caption))
		}
	}

	caption := strings.Join(captions, "\n")

	if !route.deliver(plainPrompt(filePrompt(caption, paths))) {
		received.Discard(paths)

		return
	}

	l.files.remember(route.session.ID, paths)
}

func (l *loop) finishFiles(ctx context.Context, topic topicKey, work *fileTopic) {
	delete(l.files.topics, topic)

	l.files.admitting[topic]++

	for _, message := range work.later {
		l.admit(ctx, message)
	}

	l.files.admitting[topic]--
	if l.files.admitting[topic] == 0 {
		delete(l.files.admitting, topic)
	}

	live := l.live[topic]
	if live != nil {
		l.openWaiting(live)
	}
}

func filePrompt(caption string, paths []string) string {
	lines := make([]string, 0, len(paths))
	for _, path := range paths {
		lines = append(lines, fileLinePrefix+path+fileLineSuffix)
	}

	return joinCaption(caption, strings.Join(lines, "\n"))
}
