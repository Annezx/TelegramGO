package domain

import (
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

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
	SavedPath      string    `json:"saved_path,omitempty"`
	Caption        string    `json:"caption,omitempty"`
	Progress       float64   `json:"progress,omitempty"`
	Downloading    bool      `json:"-"`
	Error          string    `json:"-"`
}

// IsWebP reports whether the attachment is a WebP image or static/animated WebP sticker.
func (a MediaAttachment) IsWebP() bool {
	return strings.EqualFold(a.MimeType, "image/webp") ||
		strings.EqualFold(filepath.Ext(a.FileName), ".webp") ||
		strings.EqualFold(filepath.Ext(a.LocalPath), ".webp")
}

// IsWebM reports whether the attachment is a WebM video clip or Telegram WebM video sticker.
func (a MediaAttachment) IsWebM() bool {
	return strings.EqualFold(a.MimeType, "video/webm") ||
		strings.EqualFold(filepath.Ext(a.FileName), ".webm") ||
		strings.EqualFold(filepath.Ext(a.LocalPath), ".webm")
}

// IsTGS reports whether the attachment is a Telegram Lottie (.tgs) vector sticker.
func (a MediaAttachment) IsTGS() bool {
	return strings.EqualFold(a.MimeType, "application/x-tgsticker") ||
		strings.EqualFold(filepath.Ext(a.FileName), ".tgs")
}

// IsStaticSticker reports whether the attachment is a static raster sticker (typically WebP/PNG).
func (a MediaAttachment) IsStaticSticker() bool {
	return a.Kind == MediaSticker && !a.IsWebM() && !a.IsTGS()
}

// IsVideoSticker reports whether the attachment is an animated WebM video sticker.
func (a MediaAttachment) IsVideoSticker() bool {
	return a.Kind == MediaSticker && a.IsWebM()
}

// IsPreviewableImage reports whether the attachment can be rendered as an inline/lightbox image preview.
func (a MediaAttachment) IsPreviewableImage() bool {
	if a.Kind == MediaPhoto || a.IsStaticSticker() {
		return true
	}
	if a.Kind == MediaDocument {
		mime := strings.ToLower(strings.TrimSpace(a.MimeType))
		if strings.HasPrefix(mime, "image/") && mime != "image/gif" && mime != "image/svg+xml" {
			return true
		}
		switch strings.ToLower(filepath.Ext(a.FileName)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".bmp":
			return true
		}
	}
	return false
}

// IsPreviewableVideo reports whether the attachment can be rendered as a video/animated preview.
func (a MediaAttachment) IsPreviewableVideo() bool {
	if a.Kind == MediaVideo || a.IsVideoSticker() {
		return true
	}
	if a.Kind == MediaDocument {
		mime := strings.ToLower(strings.TrimSpace(a.MimeType))
		if strings.HasPrefix(mime, "video/") || mime == "image/gif" {
			return true
		}
		switch strings.ToLower(filepath.Ext(a.FileName)) {
		case ".webm", ".mp4", ".mov", ".m4v", ".mkv", ".avi", ".gif":
			return true
		}
	}
	return false
}

// IsVoice reports whether the attachment is a voice message with playable audio.
func (a MediaAttachment) IsVoice() bool {
	return a.Kind == MediaVoice
}

// Message represents a single chat message.
type Message struct {
	ID                    int64            `json:"id"`
	LocalID               int64            `json:"local_id,omitempty"`
	Peer                  PeerKey          `json:"peer"`
	SenderID              int64            `json:"sender_id,omitempty"`
	SenderPeer            PeerKey          `json:"sender_peer,omitempty"`
	SenderName            string           `json:"sender_name,omitempty"`
	SenderAvatarColor     string           `json:"sender_avatar_color,omitempty"`
	SenderAvatarPhotoID   int64            `json:"sender_avatar_photo_id,omitempty"`
	SenderAvatarDCID      int              `json:"sender_avatar_dc_id,omitempty"`
	SenderAvatarFileKey   string           `json:"sender_avatar_file_key,omitempty"`
	SenderAvatarLocalPath string           `json:"sender_avatar_local_path,omitempty"`
	Outgoing              bool             `json:"outgoing"`
	Silent                bool             `json:"silent,omitempty"`
	Date                  time.Time        `json:"date"`
	EditDate              time.Time        `json:"edit_date,omitempty"`
	ReplyToID             int64            `json:"reply_to_id,omitempty"`
	ReplyPreview          string           `json:"reply_preview,omitempty"`
	Text                  string           `json:"text"`
	Entities              []TextEntity     `json:"entities,omitempty"`
	Media                 *MediaAttachment `json:"media,omitempty"`
	ReplyMarkup           *ReplyMarkup     `json:"reply_markup,omitempty"`
	Status                SendStatus       `json:"status"`
	RandomID              int64            `json:"random_id,omitempty"`
}

// EffectiveSenderPeer returns the sender's PeerKey, falling back to PeerUser from SenderID
// for backward compatibility with older cached messages.
func (m Message) EffectiveSenderPeer() PeerKey {
	if !m.SenderPeer.IsZero() {
		return m.SenderPeer
	}
	if m.SenderID != 0 {
		return PeerKey{Type: PeerUser, ID: m.SenderID}
	}
	return PeerKey{}
}

// SenderInitials returns up to two leading runes from SenderName for avatar fallback display.
func (m Message) SenderInitials() string {
	parts := strings.Fields(strings.TrimSpace(m.SenderName))
	if len(parts) == 0 {
		return "?"
	}
	r1, _ := utf8.DecodeRuneInString(parts[0])
	if len(parts) == 1 {
		return strings.ToUpper(string(r1))
	}
	r2, _ := utf8.DecodeRuneInString(parts[1])
	return strings.ToUpper(string(r1) + string(r2))
}

// EffectiveSenderColor returns SenderAvatarColor if present, or a deterministic palette hex color.
func (m Message) EffectiveSenderColor() string {
	if m.SenderAvatarColor != "" {
		return m.SenderAvatarColor
	}
	palette := []string{"#2AABEE", "#8B5CF6", "#10B981", "#F59E0B", "#EC4899", "#0EA5E9", "#14B8A6"}
	id := m.SenderID
	if id == 0 && !m.SenderPeer.IsZero() {
		id = m.SenderPeer.ID
	}
	if id == 0 && m.SenderName != "" {
		var h int64
		for _, r := range m.SenderName {
			h = h*31 + int64(r)
		}
		id = h
	}
	if id < 0 {
		id = -id
	}
	return palette[int(id)%len(palette)]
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
