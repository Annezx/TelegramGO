package tgview

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	colorCodeBg      = s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(10, 16, 26, 0.52))
	colorCodeBorder  = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.10))
	colorInlineCode  = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.10))
	colorSpoilerMask = s.LightDark(s.RGBA(148, 163, 184, 0.65), s.RGBA(100, 116, 139, 0.55))
)

// richMessageBody renders Telegram UTF-16 message entities using MyGo RichText, clickable bot commands,
// in-app tg:// & t.me/ short links, external links, inline code chips, spoilers, quotes, and code blocks.
func richMessageBody(mgr *app.AccountManager, text string, entities []domain.TextEntity) {
	if text == "" {
		return
	}

	segs := domain.ParseRichText(text, entities)
	if len(segs) == 0 {
		ui.Text(text).Style(s.Of(s.FontSize(14), s.TextColor(colorBubbleText)))
		return
	}
	if len(segs) == 1 && segs[0].Type == domain.EntityPlain && !segs[0].Bold && !segs[0].Italic && !segs[0].Strike && !segs[0].Code && !segs[0].Spoiler {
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
				renderInlineSegment(mgr, seg)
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

func renderInlineSegment(mgr *app.AccountManager, seg domain.TextSegment) {
	switch {
	case seg.Type == domain.EntityBotCommand:
		cmd := seg.Text
		ui.Text(seg.Text).
			Label("消息命令 " + seg.Text).
			Tooltip("点击发送机器人指令 " + seg.Text).
			Style(s.Of(s.TextColor(colorBrand), s.Cursor(s.CursorPointer))).
			OnClick(func() {
				if mgr != nil {
					mgr.SendBotCommand(cmd)
				}
			})

	case seg.Type == domain.EntityURL || seg.Type == domain.EntityMention:
		target := seg.URL
		if target == "" {
			target = seg.Text
		}
		if mgr != nil && domain.IsTGLink(target) {
			ui.Text(seg.Text).
				Label("打开短链 " + seg.Text).
				Tooltip("在 TelegramGO 中打开：" + target).
				Style(s.Of(s.TextColor(colorBrand), s.Underline(true), s.Cursor(s.CursorPointer))).
				OnClick(func() {
					mgr.OpenTGLink(target)
				})
			return
		}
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
