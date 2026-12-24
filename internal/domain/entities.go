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
	return segments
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
