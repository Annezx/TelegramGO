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

// ThemeMode configures the application's light/dark appearance preference.
type ThemeMode string

const (
	ThemeAuto  ThemeMode = "auto"
	ThemeLight ThemeMode = "light"
	ThemeDark  ThemeMode = "dark"
)

// NormalizeThemeMode resolves a persisted ThemeMode, falling back cleanly for legacy
// configs that only stored the boolean dark_mode flag.
func NormalizeThemeMode(mode ThemeMode, legacyDarkMode bool) ThemeMode {
	switch mode {
	case ThemeAuto, ThemeLight, ThemeDark:
		return mode
	default:
		if legacyDarkMode {
			return ThemeDark
		}
		return ThemeAuto
	}
}

// ThemeModeIndex maps ThemeMode to the 3-way segmented control order:
// 0 = Auto (自动), 1 = Light (浅色), 2 = Dark (深色).
func ThemeModeIndex(mode ThemeMode) int {
	switch mode {
	case ThemeLight:
		return 1
	case ThemeDark:
		return 2
	default:
		return 0
	}
}

// ThemeModeFromIndex maps a 3-way segmented control index back to ThemeMode.
func ThemeModeFromIndex(idx int) ThemeMode {
	switch idx {
	case 1:
		return ThemeLight
	case 2:
		return ThemeDark
	default:
		return ThemeAuto
	}
}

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
	ID              AccountID       `json:"id"`
	UserID          int64           `json:"user_id"`
	FirstName       string          `json:"first_name"`
	LastName        string          `json:"last_name,omitempty"`
	Username        string          `json:"username,omitempty"`
	Phone           string          `json:"phone,omitempty"`
	Bio             string          `json:"bio,omitempty"`
	AvatarColor     string          `json:"avatar_color,omitempty"`
	AvatarPhotoID   int64           `json:"avatar_photo_id,omitempty"`
	AvatarDCID      int             `json:"avatar_dc_id,omitempty"`
	AvatarFileKey   string          `json:"avatar_file_key,omitempty"`
	AvatarLocalPath string          `json:"avatar_local_path,omitempty"`
	LastPeer        PeerKey         `json:"last_peer,omitempty"`
	LastUnread      int             `json:"last_unread,omitempty"`
	LastActiveAt    time.Time       `json:"last_active_at"`
	Proxy           ProxyConfig     `json:"proxy,omitempty"`
	Connection      ConnectionState `json:"-"`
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
		return FormatPhoneNumber(a.Phone)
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

// e164CountryCallingCodes is the prefix-free ITU-T E.164 country calling code table
// (plus Telegram Fragment's 888 anonymous numbers) used to insert a space between the
// country code and subscriber number.
var e164CountryCallingCodes = map[string]struct{}{
	// 1-digit
	"1": {}, "7": {},
	// 2-digit
	"20": {}, "27": {},
	"30": {}, "31": {}, "32": {}, "33": {}, "34": {}, "36": {}, "39": {},
	"40": {}, "41": {}, "43": {}, "44": {}, "45": {}, "46": {}, "47": {}, "48": {}, "49": {},
	"51": {}, "52": {}, "53": {}, "54": {}, "55": {}, "56": {}, "57": {}, "58": {},
	"60": {}, "61": {}, "62": {}, "63": {}, "64": {}, "65": {}, "66": {},
	"81": {}, "82": {}, "84": {}, "86": {},
	"90": {}, "91": {}, "92": {}, "93": {}, "94": {}, "95": {}, "98": {},
	// 3-digit
	"211": {}, "212": {}, "213": {}, "216": {}, "218": {},
	"220": {}, "221": {}, "222": {}, "223": {}, "224": {}, "225": {}, "226": {}, "227": {}, "228": {}, "229": {},
	"230": {}, "231": {}, "232": {}, "233": {}, "234": {}, "235": {}, "236": {}, "237": {}, "238": {}, "239": {},
	"240": {}, "241": {}, "242": {}, "243": {}, "244": {}, "245": {}, "246": {}, "247": {}, "248": {}, "249": {},
	"250": {}, "251": {}, "252": {}, "253": {}, "254": {}, "255": {}, "256": {}, "257": {}, "258": {},
	"260": {}, "261": {}, "262": {}, "263": {}, "264": {}, "265": {}, "266": {}, "267": {}, "268": {}, "269": {},
	"290": {}, "291": {}, "297": {}, "298": {}, "299": {},
	"350": {}, "351": {}, "352": {}, "353": {}, "354": {}, "355": {}, "356": {}, "357": {}, "358": {}, "359": {},
	"370": {}, "371": {}, "372": {}, "373": {}, "374": {}, "375": {}, "376": {}, "377": {}, "378": {},
	"380": {}, "381": {}, "382": {}, "383": {}, "385": {}, "386": {}, "387": {}, "389": {},
	"420": {}, "421": {}, "423": {},
	"500": {}, "501": {}, "502": {}, "503": {}, "504": {}, "505": {}, "506": {}, "507": {}, "508": {}, "509": {},
	"590": {}, "591": {}, "592": {}, "593": {}, "594": {}, "595": {}, "596": {}, "597": {}, "598": {}, "599": {},
	"670": {}, "672": {}, "673": {}, "674": {}, "675": {}, "676": {}, "677": {}, "678": {}, "679": {},
	"680": {}, "681": {}, "682": {}, "683": {}, "685": {}, "686": {}, "687": {}, "688": {}, "689": {},
	"690": {}, "691": {}, "692": {},
	"800": {}, "808": {},
	"850": {}, "852": {}, "853": {}, "855": {}, "856": {},
	"870": {}, "878": {},
	"880": {}, "881": {}, "882": {}, "883": {}, "886": {}, "888": {},
	"960": {}, "961": {}, "962": {}, "963": {}, "964": {}, "965": {}, "966": {}, "967": {}, "968": {},
	"970": {}, "971": {}, "972": {}, "973": {}, "974": {}, "975": {}, "976": {}, "977": {}, "979": {},
	"992": {}, "993": {}, "994": {}, "995": {}, "996": {}, "998": {},
}

// FormatPhoneNumber formats an international phone number with a leading "+" and a space
// separating the country calling code from the subscriber number (e.g. "8613800138000" -> "+86 13800138000",
// "85291234567" -> "+852 91234567", "+1 415 555 0199" -> "+1 415 555 0199").
func FormatPhoneNumber(phone string) string {
	p := strings.TrimSpace(phone)
	if p == "" {
		return ""
	}
	// Preserve existing readable spacing when a space already separates country code and number.
	if idx := strings.IndexByte(p, ' '); idx > 0 {
		head := strings.TrimPrefix(p[:idx], "+")
		if _, ok := e164CountryCallingCodes[head]; ok {
			rest := strings.TrimSpace(p[idx+1:])
			if rest != "" {
				return "+" + head + " " + rest
			}
		}
	}

	raw := strings.TrimPrefix(p, "+")
	var digits strings.Builder
	digits.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch >= '0' && ch <= '9' {
			digits.WriteByte(ch)
		} else if ch != ' ' && ch != '-' && ch != '(' && ch != ')' {
			// Non-phone string; keep original trimmed value.
			return p
		}
	}
	d := digits.String()
	if d == "" {
		return p
	}
	for ccLen := 1; ccLen <= 3 && ccLen < len(d); ccLen++ {
		cc := d[:ccLen]
		if _, ok := e164CountryCallingCodes[cc]; ok {
			return "+" + cc + " " + d[ccLen:]
		}
	}
	return "+" + d
}
