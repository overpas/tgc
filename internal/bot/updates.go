package bot

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

type AttachmentKind int

const (
	AttachmentPhoto AttachmentKind = iota
	AttachmentDocument
	AttachmentVideo
	AttachmentAudio
	AttachmentAnimation
	AttachmentVoice
)

func (k AttachmentKind) String() string {
	switch k {
	case AttachmentPhoto:
		return "photo"
	case AttachmentVideo:
		return "video"
	case AttachmentAudio:
		return "audio"
	case AttachmentAnimation:
		return "animation"
	case AttachmentVoice:
		return "voice"
	case AttachmentDocument:
	}

	return "document"
}

type Attachment struct {
	Kind   AttachmentKind
	FileID string
	Name   string
	MIME   string
	Size   int64
}

type Message struct {
	ID          int64
	ChatID      int64
	ThreadID    int64
	Text        string
	Caption     string
	AlbumID     string
	Attachments []Attachment

	TopicMessage bool
	TopicName    string
}

type CreatedTopic struct {
	ChatID   int64
	ThreadID int64
	Name     string
}

type Callback struct {
	ID        string
	ChatID    int64
	ThreadID  int64
	MessageID int64
	Data      string
}

type TopicRename struct {
	ChatID   int64
	ThreadID int64
	Name     string
}

type PinLine struct {
	ChatID    int64
	MessageID int64
	PinnedID  int64
}

type Update struct {
	PinLine      *PinLine
	Message      *Message
	Callback     *Callback
	Rename       *TopicRename
	CreatedTopic *CreatedTopic
}

func (c *Client) Poll(ctx context.Context) ([]Update, error) {
	params := map[string]any{
		"offset":          c.offset,
		"timeout":         pollSeconds,
		"allowed_updates": []string{"message", "callback_query"},
	}

	timeout := pollSeconds*time.Second + pollGrace

	result, err := c.request(ctx, "getUpdates", params, timeout, retryUntilFatal)
	if err != nil {
		return nil, err
	}

	updates := make([]Update, 0)

	for _, raw := range result.List() {
		c.offset = max(c.offset, raw.Key("update_id").Int()+1)

		if update, ok := c.accept(raw); ok {
			updates = append(updates, update)
		}
	}

	return updates, nil
}

func (c *Client) accept(raw wire.Node) (Update, bool) {
	message := raw.Key("message")
	if message.Exists() {
		return c.acceptMessage(message)
	}

	query := raw.Key("callback_query")
	if !query.Exists() || query.Path("from", "id").Int() != c.ownerID {
		return Update{PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil}, false
	}

	return Update{
		PinLine: nil,
		Message: nil,
		Rename:  nil,
		Callback: &Callback{
			ID:        query.Key("id").Text(),
			ChatID:    query.Path("message", "chat", "id").Int(),
			ThreadID:  query.Path("message", "message_thread_id").Int(),
			MessageID: query.Path("message", "message_id").Int(),
			Data:      query.Key("data").Text(),
		},
		CreatedTopic: nil,
	}, true
}

func (c *Client) botID() int64 {
	number, _, _ := strings.Cut(c.token, ":")

	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return 0
	}

	return id
}

func (c *Client) acceptPinLine(message, pinned wire.Node) (Update, bool) {
	sender := message.Path("from", "id").Int()
	if sender == 0 || sender != c.botID() {
		return Update{PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil}, false
	}

	return Update{
		PinLine: &PinLine{
			ChatID:    message.Path("chat", "id").Int(),
			MessageID: message.Key("message_id").Int(),
			PinnedID:  pinned.Key("message_id").Int(),
		},
		Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil,
	}, true
}

func (c *Client) acceptMessage(message wire.Node) (Update, bool) {
	if pinned := message.Key("pinned_message"); pinned.Exists() {
		return c.acceptPinLine(message, pinned)
	}

	if message.Path("from", "id").Int() != c.ownerID {
		return Update{PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil}, false
	}

	edited := message.Key("forum_topic_edited")
	if edited.Exists() {
		name := edited.Key("name").Text()

		return Update{PinLine: nil, Message: nil, Callback: nil, CreatedTopic: nil, Rename: &TopicRename{
			ChatID:   message.Path("chat", "id").Int(),
			ThreadID: message.Key("message_thread_id").Int(),
			Name:     name,
		}}, name != ""
	}

	created := message.Key("forum_topic_created")
	if created.Exists() {
		return Update{PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: &CreatedTopic{
			ChatID:   message.Path("chat", "id").Int(),
			ThreadID: message.Key("message_thread_id").Int(),
			Name:     created.Key("name").Text(),
		}}, true
	}

	if isServiceMessage(message) {
		return Update{PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil}, false
	}

	return Update{
		PinLine: nil,
		Message: &Message{
			ID:       message.Key("message_id").Int(),
			ChatID:   message.Path("chat", "id").Int(),
			ThreadID: message.Key("message_thread_id").Int(),
			Text:     message.Key("text").Text(),
			Caption:  message.Key("caption").Text(),
			AlbumID:  message.Key("media_group_id").Text(),

			Attachments: attachmentsOf(message),

			TopicMessage: message.Key("is_topic_message").Bool(),
			TopicName:    message.Path("reply_to_message", "forum_topic_created", "name").Text(),
		},
		Callback:     nil,
		Rename:       nil,
		CreatedTopic: nil,
	}, true
}

func isServiceMessage(message wire.Node) bool {
	return slices.ContainsFunc(serviceFields(), func(field string) bool {
		return message.Key(field).Exists()
	})
}

func serviceFields() []string {
	return []string{
		"forum_topic_closed",
		"forum_topic_reopened",
		"pinned_message",
		"message_auto_delete_timer_changed",
		"chat_background_set",
		"write_access_allowed",
		"checklist_tasks_done",
		"checklist_tasks_added",
		"poll_option_added",
		"poll_option_deleted",
		"community_chat_added",
		"community_chat_joined",
		"community_chat_removed",
	}
}

func attachmentsOf(message wire.Node) []Attachment {
	var found []Attachment

	photos := message.Key("photo").List()
	if len(photos) > 0 {
		found = append(found, photoAttachment(photos))
	}

	isAnimation := message.Key("animation").Exists()

	for _, field := range attachmentFields() {
		file := message.Key(field.key)
		if file.Exists() && (field.kind != AttachmentDocument || !isAnimation) {
			found = append(found, Attachment{
				Kind: field.kind, FileID: file.Key("file_id").Text(), Name: file.Key("file_name").Text(),
				MIME: file.Key("mime_type").Text(), Size: file.Key("file_size").Int(),
			})
		}
	}

	return found
}

type attachmentField struct {
	key  string
	kind AttachmentKind
}

func attachmentFields() []attachmentField {
	return []attachmentField{
		{key: "document", kind: AttachmentDocument},
		{key: "video", kind: AttachmentVideo},
		{key: "audio", kind: AttachmentAudio},
		{key: "animation", kind: AttachmentAnimation},
		{key: "voice", kind: AttachmentVoice},
	}
}

func photoAttachment(sizes []wire.Node) Attachment {
	largest := sizes[0]

	for _, size := range sizes {
		if size.Key("file_size").Int() >= largest.Key("file_size").Int() {
			largest = size
		}
	}

	return Attachment{
		Kind: AttachmentPhoto, FileID: largest.Key("file_id").Text(), Name: "",
		MIME: "image/jpeg", Size: largest.Key("file_size").Int(),
	}
}

func Command(text string) (string, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", false
	}

	word, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	word, _, _ = strings.Cut(word, "@")

	return strings.ToLower(word), true
}
