package tgview

import (
	s "github.com/egoist/mygo/style"
)

// Telegram-inspired semantic colors that adapt automatically to light and dark themes.
var (
	colorBrand               = s.Hex("#2AABEE")
	colorSidebarBg           = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#17212B"))
	colorChatBg              = s.LightDark(s.Hex("#E7EBF0"), s.Hex("#0E1621"))
	colorHeaderBg            = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#17212B"))
	colorBubbleOut           = s.LightDark(s.Hex("#EFFDDE"), s.Hex("#2B5278"))
	colorBubbleIn            = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#182533"))
	colorBubbleText          = s.LightDark(s.Hex("#111827"), s.Hex("#F3F4F6"))
	colorBubbleMuted         = s.LightDark(s.Hex("#64748B"), s.Hex("#93A5B8"))
	colorRowHover            = s.LightDark(s.Hex("#F1F5F9"), s.Hex("#202B36"))
	colorRowSelected         = s.LightDark(s.Hex("#DCEFFE"), s.Hex("#2B5278"))
	colorRowSelectedText     = s.LightDark(s.Hex("#0F172A"), s.Hex("#FFFFFF"))
	colorRowSelectedMuted    = s.LightDark(s.Hex("#334155"), s.Hex("#CBD5E1"))
	colorOnline              = s.Hex("#22C55E")
	colorSyncing             = s.Hex("#F59E0B")
	colorSleeping            = s.Hex("#64748B")
	colorDangerBg            = s.LightDark(s.Hex("#FEE2E2"), s.Hex("#451A1A"))
	colorInfoBannerBg        = s.LightDark(s.Hex("#E0F2FE"), s.Hex("#16324A"))
	colorComposerPillBg      = s.LightDark(s.Hex("#F3F6F9"), s.Hex("#17212B"))
	colorComposerPillHover   = s.LightDark(s.Hex("#E7EDF3"), s.Hex("#202D3A"))
	colorComposerPillBorder  = s.LightDark(s.Hex("#D5DEE8"), s.Hex("#2E3A47"))
	colorComposerFocusBorder = s.LightDark(s.Hex("#2AABEE"), s.Hex("#415870"))
	colorComposerIcon        = s.LightDark(s.Hex("#475569"), s.Hex("#DCE4EE"))
	colorComposerPlaceholder = s.LightDark(s.Hex("#94A3B8"), s.Hex("#8899A6"))
)

var (
	styleRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorChatBg),
	)
	styleSidebar = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorSidebarBg),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(0, 1, 0, 0)),
	)
	styleChatPane = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorChatBg),
	)
	styleHeaderBar = s.Of(
		s.Width(s.Fill),
		s.Height(58),
		s.NoShrink(true),
		s.Background(colorHeaderBg),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(0, 0, 1, 0)),
		s.PaddingX(16),
		s.Align(s.Center),
		s.Gap(12),
	)
	bottomBarHeight float32 = 62

	styleComposerBar = s.Of(
		s.Width(s.Fill),
		s.Height(bottomBarHeight),
		s.NoShrink(true),
		s.Background(colorHeaderBg),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(1, 0, 0, 0)),
		s.PaddingX(14),
		s.Align(s.Center),
		s.Gap(10),
	)
	styleComposerCircleBtn = s.Of(
		s.Size(42, 42),
		s.NoShrink(true),
		s.Radius(21),
		s.Background(colorComposerPillBg),
		s.BorderColor(colorComposerPillBorder),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colorComposerIcon),
		s.Hover(s.Background(colorComposerPillHover)),
	)
	styleComposerSendCircleBtn = s.Of(
		s.Size(42, 42),
		s.NoShrink(true),
		s.Radius(21),
		s.Background(colorBrand),
		s.BorderColor(colorBrand),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(s.Hex("#FFFFFF")),
		s.Hover(s.Background(s.Hex("#1F9AD9"))),
	)
	styleComposerPill = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.Height(42),
		s.Radius(21),
		s.Background(colorComposerPillBg),
		s.BorderColor(colorComposerPillBorder),
		s.BorderWidth(1),
		s.Padding(0, 6, 0, 16),
		s.Align(s.Center),
		s.Gap(6),
		s.FocusWithin(s.BorderColor(colorComposerFocusBorder)),
	)
	styleInfoDrawer = s.Of(
		s.Width(280),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Background(colorSidebarBg),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(0, 0, 0, 1)),
		s.Padding(16),
		s.Gap(12),
	)
)

func parseHexOrBrand(hex string) s.Color {
	if hex == "" {
		return colorBrand
	}
	c, err := s.ParseHex(hex)
	if err != nil {
		return colorBrand
	}
	return c
}
