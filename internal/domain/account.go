package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// AccountID uniquely identifies a local Telegram account slot.
type AccountID string

// ConnectionState represents the runtime connection lifecycle of an account.
type ConnectionState string

const (
	ConnSleeping     ConnectionState = "sleeping"
	ConnDisconnected ConnectionState = "disconnected"
	ConnConnecting   ConnectionState = "connecting"
	ConnSyncing      ConnectionState = "syncing"
	ConnConnected    ConnectionState = "connected"
	ConnError        ConnectionState = "error"
)

// ProxyType defines supported proxy protocols.
type ProxyType string

const (
	ProxyNone    ProxyType = "none"
	ProxySOCKS5  ProxyType = "socks5"
	ProxyHTTP    ProxyType = "http"
	ProxyMTProto ProxyType = "mtproto"
)

// ProxyConfig configures global or per-account network proxying.
type ProxyConfig struct {
	Type           ProxyType `json:"type"`
	Host           string    `json:"host,omitempty"`
	Port           int       `json:"port,omitempty"`
	Username       string    `json:"username,omitempty"`
	Password       string    `json:"password,omitempty"`
	Secret         string    `json:"secret,omitempty"`
	OverrideGlobal bool      `json:"override_global,omitempty"`
}

// Address returns host:port when configured.
func (p ProxyConfig) Address() string {
	if p.Host == "" || p.Port <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", p.Host, p.Port)
}

// AccountProfile stores persistent metadata for a logged-in account.
type AccountProfile struct {
	ID           AccountID       `json:"id"`
	UserID       int64           `json:"user_id"`
	FirstName    string          `json:"first_name"`
	LastName     string          `json:"last_name,omitempty"`
	Username     string          `json:"username,omitempty"`
	Phone        string          `json:"phone,omitempty"`
	Bio          string          `json:"bio,omitempty"`
	AvatarColor  string          `json:"avatar_color,omitempty"`
	LastPeer     PeerKey         `json:"last_peer,omitempty"`
	LastUnread   int             `json:"last_unread,omitempty"`
	LastActiveAt time.Time       `json:"last_active_at"`
	Proxy        ProxyConfig     `json:"proxy,omitempty"`
	Connection   ConnectionState `json:"-"`
}

// DisplayName returns the formatted full name or fallback identifier.
func (a AccountProfile) DisplayName() string {
	name := strings.TrimSpace(a.FirstName + " " + a.LastName)
	if name != "" {
		return name
	}
	if a.Username != "" {
		return "@" + a.Username
	}
	if a.Phone != "" {
		return a.Phone
	}
	return string(a.ID)
}

// Initials returns up to two leading runes for avatar fallbacks.
func (a AccountProfile) Initials() string {
	parts := strings.Fields(a.DisplayName())
	if len(parts) == 0 {
		return "TG"
	}
	r1, _ := utf8.DecodeRuneInString(parts[0])
	if len(parts) == 1 {
		return strings.ToUpper(string(r1))
	}
	r2, _ := utf8.DecodeRuneInString(parts[1])
	return strings.ToUpper(string(r1) + string(r2))
}
