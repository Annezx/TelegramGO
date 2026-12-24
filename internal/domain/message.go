package domain

import "time"

// SendStatus represents delivery status of a message.
type SendStatus string

const (
	StatusSending SendStatus = "sending"
	StatusSent    SendStatus = "sent"
	StatusRead    SendStatus = "read"
	StatusFailed  SendStatus = "failed"
)

// EntityType represents a Telegram rich-text formatting entity.
type EntityType string

const (
	EntityBold    EntityType = "bold"
	EntityItalic  EntityType = "italic"
	EntityCode    EntityType = "code"
	EntityPre     EntityType = "pre"
	EntityURL     EntityType = "url"
	EntityMention EntityType = "mention"
	EntitySpoiler EntityType = "spoiler"
	EntityQuote   EntityType = "quote"
)

// TextEntity describes a UTF-16 offset/length formatting span inside a message.
type TextEntity struct {
	Type     EntityType `json:"type"`
	Offset   int        `json:"offset"`
	Length   int        `json:"length"`
	URL      string     `json:"url,omitempty"`
	Language string     `json:"language,omitempty"`
}

// MediaKind identifies optional media attached to a message.
type MediaKind string

const (
	MediaNone     MediaKind = ""
	MediaPhoto    MediaKind = "photo"
	MediaDocument MediaKind = "document"
	MediaVoice    MediaKind = "voice"
	MediaVideo    MediaKind = "video"
	MediaSticker  MediaKind = "sticker"
)

// MediaAttachment stores metadata and local cache state for message media.
type MediaAttachment struct {
	Kind      MediaKind `json:"kind"`
	FileName  string    `json:"file_name,omitempty"`
	MimeType  string    `json:"mime_type,omitempty"`
	SizeBytes int64     `json:"size_bytes,omitempty"`
	LocalPath string    `json:"local_path,omitempty"`
	Caption   string    `json:"caption,omitempty"`
	Progress  float64   `json:"progress,omitempty"`
}

// Message represents a single chat message.
type Message struct {
	ID           int64            `json:"id"`
	LocalID      int64            `json:"local_id,omitempty"`
	Peer         PeerKey          `json:"peer"`
	SenderID     int64            `json:"sender_id,omitempty"`
	SenderName   string           `json:"sender_name,omitempty"`
	Outgoing     bool             `json:"outgoing"`
	Date         time.Time        `json:"date"`
	EditDate     time.Time        `json:"edit_date,omitempty"`
	ReplyToID    int64            `json:"reply_to_id,omitempty"`
	ReplyPreview string           `json:"reply_preview,omitempty"`
	Text         string           `json:"text"`
	Entities     []TextEntity     `json:"entities,omitempty"`
	Media        *MediaAttachment `json:"media,omitempty"`
	Status       SendStatus       `json:"status"`
	RandomID     int64            `json:"random_id,omitempty"`
}

// StableKey returns a unique key for virtual list reconciliation across optimistic sends.
func (m Message) StableKey() int64 {
	if m.LocalID != 0 {
		return m.LocalID
	}
	return m.ID
}
