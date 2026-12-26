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
	EntityPlain      EntityType = "plain"
	EntityBold       EntityType = "bold"
	EntityItalic     EntityType = "italic"
	EntityCode       EntityType = "code"
	EntityPre        EntityType = "pre"
	EntityURL        EntityType = "url"
	EntityMention    EntityType = "mention"
	EntityBotCommand EntityType = "bot_command"
	EntitySpoiler    EntityType = "spoiler"
	EntityQuote      EntityType = "quote"
	EntityStrike     EntityType = "strike"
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

// MediaAttachment stores metadata, MTProto download locators, and local cache state.
type MediaAttachment struct {
	Kind           MediaKind `json:"kind"`
	IsDocument     bool      `json:"is_document,omitempty"`
	Animated       bool      `json:"animated,omitempty"`
	FileKey        string    `json:"file_key,omitempty"`
	FileID         int64     `json:"file_id,omitempty"`
	AccessHash     int64     `json:"access_hash,omitempty"`
	FileReference  []byte    `json:"file_reference,omitempty"`
	ThumbSize      string    `json:"thumb_size,omitempty"`
	ThumbFileKey   string    `json:"thumb_file_key,omitempty"`
	ThumbLocalPath string    `json:"thumb_local_path,omitempty"`
	DCID           int       `json:"dc_id,omitempty"`
	FileName       string    `json:"file_name,omitempty"`
	MimeType       string    `json:"mime_type,omitempty"`
	SizeBytes      int64     `json:"size_bytes,omitempty"`
	Width          int       `json:"width,omitempty"`
	Height         int       `json:"height,omitempty"`
	Duration       float64   `json:"duration,omitempty"`
	Waveform       []byte    `json:"waveform,omitempty"`
	LocalPath      string    `json:"local_path,omitempty"`
	Caption        string    `json:"caption,omitempty"`
	Progress       float64   `json:"progress,omitempty"`
	Downloading    bool      `json:"-"`
	Error          string    `json:"-"`
}

// IsPreviewableImage reports whether the attachment can be rendered as an image preview.
func (a MediaAttachment) IsPreviewableImage() bool {
	return a.Kind == MediaPhoto
}

// IsPreviewableVideo reports whether the attachment can be rendered as a video/animated preview.
func (a MediaAttachment) IsPreviewableVideo() bool {
	return a.Kind == MediaVideo
}

// IsVoice reports whether the attachment is a voice message with playable audio.
func (a MediaAttachment) IsVoice() bool {
	return a.Kind == MediaVoice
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
	ReplyMarkup  *ReplyMarkup     `json:"reply_markup,omitempty"`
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

// Edited reports whether the message has been edited after sending.
func (m Message) Edited() bool {
	return !m.EditDate.IsZero()
}
