package domain

import "testing"

func TestParseRichSegmentsUTF16WithCJKAndEmoji(t *testing.T) {
	// "🚀" is 2 UTF-16 code units (4 UTF-8 bytes); "中文" is 2 UTF-16 code units (6 UTF-8 bytes).
	text := "🚀 你好 TelegramGO `go test` https://mygo.run 剧透内容"

	offBold, lenBold, ok := UTF16Offset(text, "TelegramGO")
	if !ok {
		t.Fatal("missing TelegramGO")
	}
	offCode, lenCode, ok := UTF16Offset(text, "`go test`")
	if !ok {
		t.Fatal("missing code")
	}
	offURL, lenURL, ok := UTF16Offset(text, "https://mygo.run")
	if !ok {
		t.Fatal("missing url")
	}
	offSpoiler, lenSpoiler, ok := UTF16Offset(text, "剧透内容")
	if !ok {
		t.Fatal("missing spoiler")
	}

	segs := ParseRichSegments(text, []TextEntity{
		{Type: EntityBold, Offset: offBold, Length: lenBold},
		{Type: EntityCode, Offset: offCode, Length: lenCode},
		{Type: EntityURL, Offset: offURL, Length: lenURL},
		{Type: EntitySpoiler, Offset: offSpoiler, Length: lenSpoiler},
	})

	var reconstructed string
	var sawBold, sawCode, sawURL, sawSpoiler bool
	for _, seg := range segs {
		reconstructed += seg.Text
		if seg.Text == "TelegramGO" && seg.Bold {
			sawBold = true
		}
		if seg.Text == "`go test`" && seg.Code {
			sawCode = true
		}
		if seg.Text == "https://mygo.run" && seg.Type == EntityURL && seg.URL == "https://mygo.run" {
			sawURL = true
		}
		if seg.Text == "剧透内容" && seg.Spoiler {
			sawSpoiler = true
		}
	}

	if reconstructed != text {
		t.Fatalf("reconstructed text mismatch: got %q, want %q", reconstructed, text)
	}
	if !sawBold || !sawCode || !sawURL || !sawSpoiler {
		t.Fatalf("missing expected styled segments: bold=%v code=%v url=%v spoiler=%v segs=%+v",
			sawBold, sawCode, sawURL, sawSpoiler, segs)
	}
}
