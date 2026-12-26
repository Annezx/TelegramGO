package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// PeerType categorizes a Telegram peer.
type PeerType string

const (
	PeerUser    PeerType = "user"
	PeerChat    PeerType = "chat"
	PeerChannel PeerType = "channel"
)

// PeerKey uniquely identifies a chat peer within an account.
type PeerKey struct {
	Type PeerType `json:"type"`
	ID   int64    `json:"id"`
}

// String returns a canonical comparable key string.
func (k PeerKey) String() string {
	if k.Type == "" || k.ID == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", k.Type, k.ID)
}

// IsZero reports whether PeerKey is empty.
func (k PeerKey) IsZero() bool {
	return k.Type == "" || k.ID == 0
}

// DialogFolder filters dialogs in the sidebar tabs.
type DialogFolder string

const (
	FolderAll      DialogFolder = "all"
	FolderDirect   DialogFolder = "direct"
	FolderGroups   DialogFolder = "groups"
	FolderChannels DialogFolder = "channels"
	FolderUnread   DialogFolder = "unread"
)

// Dialog represents a single conversation entry in an account's chat list.
type Dialog struct {
	Peer              PeerKey   `json:"peer"`
	AccessHash        int64     `json:"access_hash,omitempty"`
	Title             string    `json:"title"`
	Username          string    `json:"username,omitempty"`
	AvatarColor       string    `json:"avatar_color,omitempty"`
	AvatarPhotoID     int64     `json:"avatar_photo_id,omitempty"`
	AvatarDCID        int       `json:"avatar_dc_id,omitempty"`
	AvatarFileKey     string    `json:"avatar_file_key,omitempty"`
	AvatarLocalPath   string    `json:"avatar_local_path,omitempty"`
	IsBot             bool      `json:"is_bot,omitempty"`
	IsVerified        bool      `json:"is_verified,omitempty"`
	IsMuted           bool      `json:"is_muted,omitempty"`
	IsPinned          bool      `json:"is_pinned,omitempty"`
	PinnedOrder       int       `json:"pinned_order,omitempty"`
	IsOnline          bool      `json:"is_online,omitempty"`
	MemberCount       int       `json:"member_count,omitempty"`
	LastMessageID     int64     `json:"last_message_id,omitempty"`
	LastMessageSender string    `json:"last_message_sender,omitempty"`
	LastMessageText   string    `json:"last_message_text,omitempty"`
	LastMessageAt     time.Time `json:"last_message_at"`
	UnreadCount       int       `json:"unread_count,omitempty"`
	ReadInboxMaxID    int64     `json:"read_inbox_max_id,omitempty"`
	ReadOutboxMaxID   int64     `json:"read_outbox_max_id,omitempty"`
	Draft             string    `json:"draft,omitempty"`
}

// Initials returns up to two leading runes for avatar display.
func (d Dialog) Initials() string {
	parts := strings.Fields(strings.TrimSpace(d.Title))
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

// MatchesFolder reports whether the dialog belongs to the selected folder tab.
func (d Dialog) MatchesFolder(folder DialogFolder) bool {
	switch folder {
	case FolderDirect:
		return d.Peer.Type == PeerUser
	case FolderGroups:
		return d.Peer.Type == PeerChat
	case FolderChannels:
		return d.Peer.Type == PeerChannel
	case FolderUnread:
		return d.UnreadCount > 0
	default:
		return true
	}
}
