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

// DialogFolder filters dialogs in the sidebar tabs (kept for legacy compatibility).
type DialogFolder string

const (
	FolderAll      DialogFolder = "all"
	FolderDirect   DialogFolder = "direct"
	FolderGroups   DialogFolder = "groups"
	FolderChannels DialogFolder = "channels"
	FolderUnread   DialogFolder = "unread"
	FolderBots     DialogFolder = "bots"
)

// MTProto peer folder IDs (0 = Main chat list, 1 = Archived chats).
const (
	PeerFolderMain    = 0
	PeerFolderArchive = 1
)

// DialogFilter represents a Telegram chat folder tab (either built-in default or synced via messages.getDialogFilters).
type DialogFilter struct {
	ID              int       `json:"id"`
	Title           string    `json:"title"`
	Emoticon        string    `json:"emoticon,omitempty"`
	IsDefaultAll    bool      `json:"is_default_all,omitempty"`
	Contacts        bool      `json:"contacts,omitempty"`
	NonContacts     bool      `json:"non_contacts,omitempty"`
	Groups          bool      `json:"groups,omitempty"`
	Broadcasts      bool      `json:"broadcasts,omitempty"`
	Bots            bool      `json:"bots,omitempty"`
	ExcludeMuted    bool      `json:"exclude_muted,omitempty"`
	ExcludeRead     bool      `json:"exclude_read,omitempty"`
	ExcludeArchived bool      `json:"exclude_archived,omitempty"`
	PinnedPeers     []PeerKey `json:"pinned_peers,omitempty"`
	IncludePeers    []PeerKey `json:"include_peers,omitempty"`
	ExcludePeers    []PeerKey `json:"exclude_peers,omitempty"`
}

// DefaultDialogFilters returns the macOS Telegram default sidebar folder tabs when the account
// has no custom MTProto dialog filters configured (or before online sync completes).
func DefaultDialogFilters() []DialogFilter {
	return []DialogFilter{
		{
			ID:              0,
			Title:           "所有聊天",
			IsDefaultAll:    true,
			ExcludeArchived: true,
		},
		{
			ID:              -1,
			Title:           "未读",
			Contacts:        true,
			NonContacts:     true,
			Groups:          true,
			Broadcasts:      true,
			Bots:            true,
			ExcludeRead:     true,
			ExcludeArchived: true,
		},
		{
			ID:              -2,
			Title:           "机器人",
			Bots:            true,
			ExcludeArchived: true,
		},
	}
}

// Matches reports whether dialog d belongs to this folder filter following Telegram's folder rules.
func (f DialogFilter) Matches(d Dialog) bool {
	if f.IsDefaultAll {
		return !d.IsArchived()
	}
	for _, ex := range f.ExcludePeers {
		if ex == d.Peer {
			return false
		}
	}
	for _, inc := range f.IncludePeers {
		if inc == d.Peer {
			return true
		}
	}
	for _, pin := range f.PinnedPeers {
		if pin == d.Peer {
			return true
		}
	}
	if f.ExcludeArchived && d.IsArchived() {
		return false
	}
	if f.ExcludeMuted && d.IsMuted {
		return false
	}
	if f.ExcludeRead && !d.IsUnread() {
		return false
	}

	// Category inclusion matching.
	hasCategoryFlag := f.Contacts || f.NonContacts || f.Groups || f.Broadcasts || f.Bots
	if !hasCategoryFlag {
		return false
	}
	if d.IsBot {
		return f.Bots
	}
	switch d.Peer.Type {
	case PeerUser:
		return f.Contacts || f.NonContacts
	case PeerChat:
		return f.Groups
	case PeerChannel:
		if d.IsMegagroup {
			return f.Groups
		}
		if d.IsBroadcast {
			return f.Broadcasts
		}
		// Legacy cached channels without explicit flag match Broadcasts or Groups.
		return f.Broadcasts || f.Groups
	default:
		return false
	}
}

// UnreadSummary computes the unread dialog badge count for this folder tab and whether any
// unread dialog inside it is unmuted (unmuted => vibrant blue badge; all muted => muted grey badge).
func (f DialogFilter) UnreadSummary(dialogs []Dialog) (unreadChats int, hasUnmuted bool) {
	if f.IsDefaultAll {
		return 0, false
	}
	for _, d := range dialogs {
		if !f.Matches(d) || !d.IsUnread() {
			continue
		}
		unreadChats++
		if !d.IsMuted {
			hasUnmuted = true
		}
	}
	return unreadChats, hasUnmuted
}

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
	FolderID          int       `json:"folder_id,omitempty"`
	IsBot             bool      `json:"is_bot,omitempty"`
	IsBroadcast       bool      `json:"is_broadcast,omitempty"`
	IsMegagroup       bool      `json:"is_megagroup,omitempty"`
	NotJoined         bool      `json:"not_joined,omitempty"`
	JoinRequest       bool      `json:"join_request,omitempty"`
	JoinRequestSent   bool      `json:"join_request_sent,omitempty"`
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
	UnreadMark        bool      `json:"unread_mark,omitempty"`
	ReadInboxMaxID    int64     `json:"read_inbox_max_id,omitempty"`
	ReadOutboxMaxID   int64     `json:"read_outbox_max_id,omitempty"`
	Draft             string    `json:"draft,omitempty"`
}

// IsArchived reports whether this dialog lives in Telegram's Archived Chats folder (folder_id=1).
func (d Dialog) IsArchived() bool {
	return d.FolderID == PeerFolderArchive
}

// IsGroup reports whether this dialog is a basic group or supergroup/megagroup (as opposed to a 1:1 chat or broadcast channel).
func (d Dialog) IsGroup() bool {
	return d.Peer.Type == PeerChat || (d.Peer.Type == PeerChannel && d.IsMegagroup)
}

// IsChannel reports whether this dialog is a broadcast channel (PeerChannel that is not a supergroup).
func (d Dialog) IsChannel() bool {
	return d.Peer.Type == PeerChannel && !d.IsMegagroup
}

// CanJoin reports whether this dialog is a public group/supergroup/channel the current user has not joined yet.
func (d Dialog) CanJoin() bool {
	return d.NotJoined && d.Peer.Type == PeerChannel
}

// JoinActionLabel returns the localized primary action label for joining this group or channel.
func (d Dialog) JoinActionLabel() string {
	if d.JoinRequestSent {
		if d.IsGroup() {
			return "已提交入群申请（等待审批）"
		}
		return "已提交加入申请（等待审批）"
	}
	if d.JoinRequest {
		if d.IsGroup() {
			return "申请加入群组"
		}
		return "申请加入频道"
	}
	if d.IsGroup() {
		return "加入群组"
	}
	return "加入频道"
}

// IsUnread reports whether this dialog has unread messages or was manually marked unread.
func (d Dialog) IsUnread() bool {
	return d.UnreadCount > 0 || d.UnreadMark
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

// MatchesFolder reports whether the dialog belongs to the selected legacy folder enum.
func (d Dialog) MatchesFolder(folder DialogFolder) bool {
	if d.IsArchived() {
		return false
	}
	switch folder {
	case FolderDirect:
		return d.Peer.Type == PeerUser && !d.IsBot
	case FolderGroups:
		return d.Peer.Type == PeerChat
	case FolderChannels:
		return d.Peer.Type == PeerChannel
	case FolderUnread:
		return d.IsUnread()
	case FolderBots:
		return d.IsBot
	default:
		return true
	}
}
