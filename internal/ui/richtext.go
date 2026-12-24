package tgview

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	colorCodeBg      = s.LightDark(s.Hex("#EEF2F6"), s.Hex("#0F1822"))
	colorCodeBorder  = s.LightDark(s.Hex("#D8E0E8"), s.Hex("#263445"))
	colorInlineCode  = s.LightDark(s.Hex("#E8EEF5"), s.Hex("#243447"))
	colorSpoilerMask = s.LightDark(s.Hex("#CBD5E1"), s.Hex("#334155"))
)

// richMessageBody renders Telegram UTF-16 message entities using MyGo RichText, Links,
// inline code chips, clickable spoiler reveals, quotes, and copyable code blocks.
func richMessageBody(text string, entities []domain.TextEntity) {
	if text == "" {
		return
	}
	if len(entities) == 0 {
		ui.Text(text).Style(s.Of(s.FontSize(14), s.TextColor(colorBubbleText)))
		return
	}

	segs := domain.ParseRichSegments(text, entities)
	if len(segs) == 0 {
		ui.Text(text).Style(s.Of(s.FontSize(14), s.TextColor(colorBubbleText)))
		return
	}

	// Group contiguous inline runs vs block-level Pre / Quote segments.
	var inlineBuf []domain.TextSegment
	flushInline := func() {
		if len(inlineBuf) == 0 {
			return
		}
		runs := append([]domain.TextSegment(nil), inlineBuf...)
		inlineBuf = inlineBuf[:0]
		ui.RichText(func() {
			for _, seg := range runs {
				renderInlineSegment(seg)
			}
		}).Style(s.Of(s.FontSize(14), s.TextColor(colorBubbleText)))
	}

	for _, seg := range segs {
		switch seg.Type {
		case domain.EntityPre:
			flushInline()
			renderCodeBlock(seg)
		case domain.EntityQuote:
			flushInline()
			renderQuoteBlock(seg)
		default:
			inlineBuf = append(inlineBuf, seg)
		}
	}
	flushInline()
}

func renderInlineSegment(seg domain.TextSegment) {
	switch {
	case seg.Type == domain.EntityURL || seg.Type == domain.EntityMention:
		if seg.URL != "" {
			ui.Link(seg.Text, seg.URL).Style(s.TextColor(colorBrand))
			return
		}
		ui.Text(seg.Text).Style(s.TextColor(colorBrand))

	case seg.Spoiler:
		revealed := ui.NewSignal(false)
		ui.Text(seg.Text).
			Tooltip("点击显示隐藏剧透内容").
			Style(s.Of(
				s.Padding(1, 5),
				s.Radius(4),
				s.Dynamic(func() s.Attr {
					if revealed.Get() {
						return s.Of(s.Background(colorInlineCode), s.TextColor(colorBubbleText))
					}
					return s.Of(s.Background(colorSpoilerMask), s.TextColor(s.Transparent))
				}),
			)).
			OnClick(func() {
				revealed.Set(!revealed.Peek())
			})

	case seg.Code:
		ui.Text(seg.Text).Style(s.Of(
			s.Font("monospace"),
			s.FontSize(13),
			s.Background(colorInlineCode),
			s.Padding(1, 5),
			s.Radius(4),
			s.MarginX(2),
		))

	default:
		attrs := make([]s.Attr, 0, 3)
		if seg.Bold {
			attrs = append(attrs, s.FontWeight(s.Bold))
		}
		if seg.Italic {
			attrs = append(attrs, s.Italic(true))
		}
		if seg.Strike {
			attrs = append(attrs, s.Strikethrough(true))
		}
		el := ui.Text(seg.Text)
		if len(attrs) > 0 {
			el.Style(attrs...)
		}
	}
}

func renderCodeBlock(seg domain.TextSegment) {
	c := ui.Current()
	codeText := strings.Trim(seg.Text, "\n")
	lang := seg.Language
	if lang == "" {
		lang = "code"
	}
	ui.Column().Style(s.Of(
		s.Width(s.Fill),
		s.Background(colorCodeBg),
		s.BorderColor(colorCodeBorder),
		s.BorderWidth(1),
		s.Radius(8),
		s.Padding(8, 10),
		s.Gap(6),
	)).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))).Children(func() {
			ui.Text(lang).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted), s.FontWeight(s.Semibold)))
			ui.Button("复制代码").Style(s.FontSize(11)).OnClick(func() {
				c.WriteClipboard(codeText)
				c.Toast("已复制代码块")
			})
		})
		ui.Text(codeText).Style(s.Of(
			s.Font("monospace"),
			s.FontSize(12),
			s.TextColor(colorBubbleText),
		))
	})
}

func renderQuoteBlock(seg domain.TextSegment) {
	ui.Row().Style(s.Of(
		s.Width(s.Fill),
		s.Padding(6, 10),
		s.Radius(6),
		s.Background(colorInlineCode),
		s.Gap(8),
	)).Children(func() {
		ui.Box().Style(s.Of(s.Width(3), s.Radius(2), s.Background(colorBrand)))
		ui.Text(seg.Text).Style(s.Of(s.FontSize(13), s.Italic(true), s.TextColor(colorBubbleText)))
	})
}
