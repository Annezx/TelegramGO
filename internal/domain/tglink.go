package domain

import (
	"net/url"
	"strconv"
	"strings"
)

// TGLinkKind classifies parsed tg:// and t.me/ short links.
type TGLinkKind string

const (
	TGLinkResolve     TGLinkKind = "resolve"
	TGLinkJoinInvite  TGLinkKind = "join_invite"
	TGLinkPrivatePost TGLinkKind = "private_post"
	TGLinkUserID      TGLinkKind = "user_id"
	TGLinkShare       TGLinkKind = "share"
	TGLinkProxy       TGLinkKind = "proxy"
	TGLinkPhone       TGLinkKind = "phone"
)

// TGLink represents a parsed Telegram deep link or short link (tg://, t.me/, telegram.me/, @username).
type TGLink struct {
	Kind       TGLinkKind
	Raw        string
	Username   string
	PostID     int64
	ChannelID  int64
	UserID     int64
	InviteHash string
	StartParam string
	StartGroup string
	Text       string
	URL        string
	Phone      string
	Proxy      *ProxyConfig
}

// IsTGLink reports whether raw can be handled in-app as a Telegram deep/short link or @username.
func IsTGLink(raw string) bool {
	_, ok := ParseTGLink(raw)
	return ok
}

// ParseTGLink parses tg:// custom scheme links, t.me / telegram.me / telegram.dog short links,
// and bare @username handles into structured navigation targets.
func ParseTGLink(raw string) (TGLink, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, "<>\"'")
	trimmed = strings.TrimRight(trimmed, ".,;:!?)]}，。；：！？）】》")
	if trimmed == "" {
		return TGLink{}, false
	}

	// Bare @username mention.
	if strings.HasPrefix(trimmed, "@") && !strings.ContainsAny(trimmed, " \t\r\n/") {
		user := strings.TrimPrefix(trimmed, "@")
		if isValidTGUsername(user) {
			return TGLink{
				Kind:     TGLinkResolve,
				Raw:      trimmed,
				Username: user,
			}, true
		}
		return TGLink{}, false
	}

	lower := strings.ToLower(trimmed)

	// Normalize schemeless short links like "t.me/telegram" or "telegram.me/+abc".
	normalized := trimmed
	if strings.HasPrefix(lower, "t.me/") ||
		strings.HasPrefix(lower, "www.t.me/") ||
		strings.HasPrefix(lower, "telegram.me/") ||
		strings.HasPrefix(lower, "www.telegram.me/") ||
		strings.HasPrefix(lower, "telegram.dog/") {
		normalized = "https://" + trimmed
		lower = "https://" + lower
	}

	if strings.HasPrefix(lower, "tg://") {
		return parseTGScheme(trimmed, normalized)
	}
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		return parseTMeURL(trimmed, normalized)
	}
	return TGLink{}, false
}

func parseTGScheme(raw, normalized string) (TGLink, bool) {
	u, err := url.Parse(normalized)
	if err != nil {
		return TGLink{}, false
	}
	host := strings.ToLower(u.Host)
	q := u.Query()

	switch host {
	case "resolve":
		domainName := strings.TrimPrefix(strings.TrimSpace(q.Get("domain")), "@")
		if domainName != "" && isValidTGUsername(domainName) {
			postID, _ := strconv.ParseInt(q.Get("post"), 10, 64)
			return TGLink{
				Kind:       TGLinkResolve,
				Raw:        raw,
				Username:   domainName,
				PostID:     postID,
				StartParam: q.Get("start"),
				StartGroup: q.Get("startgroup"),
				Text:       q.Get("text"),
			}, true
		}
		if phone := strings.TrimSpace(q.Get("phone")); phone != "" {
			return TGLink{
				Kind:  TGLinkPhone,
				Raw:   raw,
				Phone: phone,
				Text:  q.Get("text"),
			}, true
		}
		return TGLink{}, false

	case "join":
		hash := strings.TrimSpace(q.Get("invite"))
		if hash == "" {
			return TGLink{}, false
		}
		return TGLink{
			Kind:       TGLinkJoinInvite,
			Raw:        raw,
			InviteHash: hash,
		}, true

	case "privatepost":
		chID, err := strconv.ParseInt(strings.TrimSpace(q.Get("channel")), 10, 64)
		if err != nil || chID <= 0 {
			return TGLink{}, false
		}
		postID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("post")), 10, 64)
		return TGLink{
			Kind:      TGLinkPrivatePost,
			Raw:       raw,
			ChannelID: chID,
			PostID:    postID,
		}, true

	case "user":
		uid, err := strconv.ParseInt(strings.TrimSpace(q.Get("id")), 10, 64)
		if err != nil || uid <= 0 {
			return TGLink{}, false
		}
		return TGLink{
			Kind:   TGLinkUserID,
			Raw:    raw,
			UserID: uid,
		}, true

	case "openmessage":
		uid, err := strconv.ParseInt(strings.TrimSpace(q.Get("user_id")), 10, 64)
		if err != nil || uid <= 0 {
			return TGLink{}, false
		}
		msgID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("message_id")), 10, 64)
		return TGLink{
			Kind:   TGLinkUserID,
			Raw:    raw,
			UserID: uid,
			PostID: msgID,
		}, true

	case "msg", "msg_url":
		text := q.Get("text")
		shareURL := q.Get("url")
		if text == "" && shareURL == "" {
			return TGLink{}, false
		}
		return TGLink{
			Kind: TGLinkShare,
			Raw:  raw,
			URL:  shareURL,
			Text: text,
		}, true

	case "socks", "proxy":
		server := strings.TrimSpace(q.Get("server"))
		port, _ := strconv.Atoi(strings.TrimSpace(q.Get("port")))
		if server == "" || port <= 0 {
			return TGLink{}, false
		}
		return TGLink{
			Kind: TGLinkProxy,
			Raw:  raw,
			Proxy: &ProxyConfig{
				Type:     ProxySOCKS5,
				Host:     server,
				Port:     port,
				Username: q.Get("user"),
				Password: q.Get("pass"),
			},
		}, true
	}

	return TGLink{}, false
}

func parseTMeURL(raw, normalized string) (TGLink, bool) {
	u, err := url.Parse(normalized)
	if err != nil {
		return TGLink{}, false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	if host != "t.me" && host != "telegram.me" && host != "telegram.dog" {
		return TGLink{}, false
	}

	path := strings.Trim(u.Path, "/")
	if path == "" {
		return TGLink{}, false
	}
	segs := strings.Split(path, "/")
	q := u.Query()
	first := segs[0]
	firstLower := strings.ToLower(first)

	// 1. Private invite (+hash) vs phone link (+digits).
	if strings.HasPrefix(first, "+") && len(first) > 1 {
		body := first[1:]
		if isDigitsOnly(body) && len(body) >= 7 && len(body) <= 15 {
			return TGLink{
				Kind:  TGLinkPhone,
				Raw:   raw,
				Phone: "+" + body,
				Text:  q.Get("text"),
			}, true
		}
		return TGLink{
			Kind:       TGLinkJoinInvite,
			Raw:        raw,
			InviteHash: body,
		}, true
	}

	// 2. Legacy invite link: t.me/joinchat/<hash>.
	if firstLower == "joinchat" && len(segs) >= 2 && segs[1] != "" {
		return TGLink{
			Kind:       TGLinkJoinInvite,
			Raw:        raw,
			InviteHash: segs[1],
		}, true
	}

	// 3. Private channel/supergroup post link: t.me/c/<channel_id>/<post_id> or t.me/c/<channel_id>/<topic>/<post_id>.
	if firstLower == "c" && len(segs) >= 2 {
		chID, err := strconv.ParseInt(segs[1], 10, 64)
		if err != nil || chID <= 0 {
			return TGLink{}, false
		}
		var postID int64
		if len(segs) >= 3 {
			postID, _ = strconv.ParseInt(segs[len(segs)-1], 10, 64)
		}
		return TGLink{
			Kind:      TGLinkPrivatePost,
			Raw:       raw,
			ChannelID: chID,
			PostID:    postID,
		}, true
	}

	// 4. Share link: t.me/share/url?url=...&text=...
	if firstLower == "share" {
		shareURL := q.Get("url")
		text := q.Get("text")
		if shareURL == "" && text == "" {
			return TGLink{}, false
		}
		return TGLink{
			Kind: TGLinkShare,
			Raw:  raw,
			URL:  shareURL,
			Text: text,
		}, true
	}

	// 5. Proxy link: t.me/socks?server=...&port=...
	if firstLower == "socks" || firstLower == "proxy" {
		server := strings.TrimSpace(q.Get("server"))
		port, _ := strconv.Atoi(strings.TrimSpace(q.Get("port")))
		if server == "" || port <= 0 {
			return TGLink{}, false
		}
		return TGLink{
			Kind: TGLinkProxy,
			Raw:  raw,
			Proxy: &ProxyConfig{
				Type:     ProxySOCKS5,
				Host:     server,
				Port:     port,
				Username: q.Get("user"),
				Password: q.Get("pass"),
			},
		}, true
	}

	// 6. Public username / channel / bot / post link: t.me/<username>[/<post_id>][?start=...|?text=...].
	if isValidTGUsername(first) {
		var postID int64
		if len(segs) >= 2 {
			if id, perr := strconv.ParseInt(segs[len(segs)-1], 10, 64); perr == nil && id > 0 {
				postID = id
			}
		}
		return TGLink{
			Kind:       TGLinkResolve,
			Raw:        raw,
			Username:   first,
			PostID:     postID,
			StartParam: q.Get("start"),
			StartGroup: q.Get("startgroup"),
			Text:       q.Get("text"),
		}, true
	}

	return TGLink{}, false
}

func isValidTGUsername(s string) bool {
	if len(s) < 3 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
