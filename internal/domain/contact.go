package domain

import (
	"strings"
	"time"
)

// SidebarTab identifies the active view selected by the floating liquid-glass navigation pill
// hovering above the bottom account switcher bar.
type SidebarTab int

const (
	SidebarTabContacts SidebarTab = 0
	SidebarTabChats    SidebarTab = 1
	SidebarTabProfile  SidebarTab = 2
)

// Contact represents a Telegram user in the active account's contact book.
type Contact struct {
	UserID          int64
	AccessHash      int64
	FirstName       string
	LastName        string
	Username        string
	Phone           string
	AvatarColor     string
	AvatarPhotoID   int64
	AvatarDCID      int
	AvatarFileKey   string
	AvatarLocalPath string
	IsOnline        bool
	LastSeen        time.Time
	StatusText      string
	IsMutual        bool
}

// PeerKey returns the direct-message PeerKey for this contact.
func (c Contact) PeerKey() PeerKey {
	return PeerKey{Type: PeerUser, ID: c.UserID}
}

// DisplayName returns the contact's full name, falling back to @username or formatted phone.
func (c Contact) DisplayName() string {
	name := strings.TrimSpace(c.FirstName + " " + c.LastName)
	if name != "" {
		return name
	}
	if c.Username != "" {
		return "@" + c.Username
	}
	if c.Phone != "" {
		return FormatPhoneNumber(c.Phone)
	}
	return "Telegram 用户"
}

// Initials returns up to two uppercase letters / CJK characters for avatar fallback badges.
func (c Contact) Initials() string {
	return AccountProfile{
		FirstName: c.FirstName,
		LastName:  c.LastName,
		Username:  c.Username,
		Phone:     c.Phone,
	}.Initials()
}

// ProfileUpdateRequest carries editable self-account profile fields.
type ProfileUpdateRequest struct {
	FirstName string
	LastName  string
	Bio       string
	Username  string
}
