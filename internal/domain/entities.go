package domain

import (
	"slices"
	"strings"
	"unicode/utf16"
)

// TextSegment represents a contiguous piece of message text resolved from UTF-16 Telegram entities.
type TextSegment struct {
	Text     string
	Type     EntityType
	URL      string
	Language string
	Bold     bool
	Italic   bool
	Strike   bool
	Code     bool
	Spoiler  bool
}

// ParseRichSegments converts Telegram UTF-16 MessageEntity spans into ordered UTF-8 TextSegments.
// Telegram encodes entity Offset and Length in UTF-16 code units (surrogate pairs count as 2),
// so this helper maps code-unit indices cleanly onto UTF-8 slices without corrupting CJK or Emoji.
func ParseRichSegments(text string, entities []TextEntity) []TextSegment {
	if text == "" {
		return nil
	}
	if len(entities) == 0 {
		return []TextSegment{{Text: text, Type: EntityPlain}}
	}

	// Build UTF-16 code-unit offset -> UTF-8 byte offset table.
	// Every rune occupies 1 or 2 UTF-16 code units.
	u16ToByte := make([]int, 0, len(text)+1)
	for byteIdx, r := range text {
		u16Len := utf16.RuneLen(r)
		if u16Len < 1 {
			u16Len = 1
		}
		for range u16Len {
			u16ToByte = append(u16ToByte, byteIdx)
		}
	}
	totalU16 := len(u16ToByte)
	u16ToByte = append(u16ToByte, len(text))

	// Collect all clamped boundary points in UTF-16 coordinates.
	points := make([]int, 0, len(entities)*2+2)
	points = append(points, 0, totalU16)

	type span struct {
		start int
		end   int
		ent   TextEntity
	}
	spans := make([]span, 0, len(entities))
	for _, e := range entities {
		if e.Length <= 0 {
			continue
		}
		start := max(0, min(e.Offset, totalU16))
		end := max(start, min(e.Offset+e.Length, totalU16))
		if start == end {
			continue
		}
		spans = append(spans, span{start: start, end: end, ent: e})
		points = append(points, start, end)
	}
	if len(spans) == 0 {
		return []TextSegment{{Text: text, Type: EntityPlain}}
	}

	slices.Sort(points)
	points = slices.Compact(points)

	segments := make([]TextSegment, 0, len(points))
	for i := 0; i < len(points)-1; i++ {
		a, b := points[i], points[i+1]
		byteStart, byteEnd := u16ToByte[a], u16ToByte[b]
		if byteEnd <= byteStart {
			continue
		}
		seg := TextSegment{
			Text: text[byteStart:byteEnd],
			Type: EntityPlain,
		}
		for _, sp := range spans {
			if sp.start <= a && b <= sp.end {
				switch sp.ent.Type {
				case EntityBold:
					seg.Bold = true
				case EntityItalic:
					seg.Italic = true
				case EntityStrike:
					seg.Strike = true
				case EntityCode:
					seg.Code = true
					if seg.Type == EntityPlain {
						seg.Type = EntityCode
					}
				case EntityPre:
					seg.Type = EntityPre
					seg.Code = true
					if sp.ent.Language != "" {
						seg.Language = sp.ent.Language
					}
				case EntityQuote:
					if seg.Type == EntityPlain {
						seg.Type = EntityQuote
					}
				case EntitySpoiler:
					seg.Spoiler = true
					if seg.Type == EntityPlain {
						seg.Type = EntitySpoiler
					}
				case EntityURL:
					seg.Type = EntityURL
					if sp.ent.URL != "" {
						seg.URL = sp.ent.URL
					} else {
						seg.URL = normalizeURL(seg.Text)
					}
				case EntityMention:
					if seg.Type == EntityPlain {
						seg.Type = EntityMention
					}
					handle := strings.TrimPrefix(strings.TrimSpace(seg.Text), "@")
					if handle != "" {
						seg.URL = "https://t.me/" + handle
					}
				case EntityBotCommand:
					if seg.Type == EntityPlain {
						seg.Type = EntityBotCommand
					}
				}
			}
		}
		// Merge adjacent identical segments (can happen if a surrogate split point wasn't aligned).
		if len(segments) > 0 && canMerge(segments[len(segments)-1], seg) {
			segments[len(segments)-1].Text += seg.Text
			continue
		}
		segments = append(segments, seg)
	}
	return autoLinkifyPlainSegments(segments)
}

// ParseRichText converts text + entities into renderable segments, also detecting inline tg:// and t.me/ short links
// even when entities is empty.
func ParseRichText(text string, entities []TextEntity) []TextSegment {
	if len(entities) == 0 {
		if text == "" {
			return nil
		}
		return autoLinkifyPlainSegments([]TextSegment{{Text: text, Type: EntityPlain}})
	}
	return ParseRichSegments(text, entities)
}

func autoLinkifyPlainSegments(in []TextSegment) []TextSegment {
	out := make([]TextSegment, 0, len(in))
	for _, seg := range in {
		if seg.Type != EntityPlain || seg.Code || seg.Spoiler {
			out = append(out, seg)
			continue
		}
		out = append(out, splitPlainTGLinks(seg)...)
	}
	return out
}

func splitPlainTGLinks(seg TextSegment) []TextSegment {
	s := seg.Text
	if !strings.Contains(s, "tg://") &&
		!strings.Contains(s, "t.me/") &&
		!strings.Contains(s, "telegram.me/") &&
		!strings.Contains(s, "telegram.dog/") {
		return []TextSegment{seg}
	}

	var out []TextSegment
	pos := 0
	for pos < len(s) {
		nextIdx := -1
		for _, marker := range []string{"tg://", "https://t.me/", "http://t.me/", "https://telegram.me/", "http://telegram.me/", "https://telegram.dog/", "t.me/", "telegram.me/", "telegram.dog/"} {
			if idx := strings.Index(s[pos:], marker); idx >= 0 {
				abs := pos + idx
				// Avoid matching "t.me/" inside "https://t.me/" or "foo.t.me/".
				if marker == "t.me/" || marker == "telegram.me/" || marker == "telegram.dog/" {
					if abs > 0 {
						prev := s[abs-1]
						if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '/' || prev == '.' {
							continue
						}
					}
				}
				if nextIdx < 0 || abs < nextIdx {
					nextIdx = abs
				}
			}
		}
		if nextIdx < 0 {
			tail := seg
			tail.Text = s[pos:]
			out = append(out, tail)
			break
		}
		if nextIdx > pos {
			head := seg
			head.Text = s[pos:nextIdx]
			out = append(out, head)
		}
		end := nextIdx
		for end < len(s) {
			ch := s[end]
			if ch <= ' ' || ch == '"' || ch == '\'' || ch == '<' || ch == '>' || ch >= 0x80 {
				break
			}
			end++
		}
		token := strings.TrimRight(s[nextIdx:end], ".,;:!?)]}")
		end = nextIdx + len(token)
		if _, ok := ParseTGLink(token); ok {
			linkSeg := seg
			linkSeg.Type = EntityURL
			linkSeg.Text = token
			linkSeg.URL = normalizeURL(token)
			out = append(out, linkSeg)
		} else {
			plain := seg
			plain.Text = s[nextIdx:end]
			out = append(out, plain)
		}
		pos = end
	}
	return out
}

func canMerge(a, b TextSegment) bool {
	return a.Type == b.Type &&
		a.URL == b.URL &&
		a.Language == b.Language &&
		a.Bold == b.Bold &&
		a.Italic == b.Italic &&
		a.Strike == b.Strike &&
		a.Code == b.Code &&
		a.Spoiler == b.Spoiler
}

func normalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "tg://") {
		return raw
	}
	return "https://" + raw
}

// UTF16Offset computes the UTF-16 code unit offset of a substring inside s (handy for building test/mock entities).
func UTF16Offset(s, substr string) (offset, length int, ok bool) {
	idx := strings.Index(s, substr)
	if idx < 0 {
		return 0, 0, false
	}
	return UTF16Len(s[:idx]), UTF16Len(substr), true
}

// UTF16Len returns the number of UTF-16 code units needed to encode s.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		l := utf16.RuneLen(r)
		if l < 1 {
			l = 1
		}
		n += l
	}
	return n
}
