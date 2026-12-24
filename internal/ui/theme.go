package tgview

import (
	s "github.com/egoist/mygo/style"
)

// Telegram-inspired semantic colors that adapt automatically to light and dark themes.
var (
	colorBrand        = s.Hex("#2AABEE")
	colorBrandHover   = s.Hex("#229ED9")
	colorRailBg       = s.LightDark(s.Hex("#17212B"), s.Hex("#0E1621"))
	colorRailBorder   = s.LightDark(s.Hex("#233140"), s.Hex("#1B2735"))
	colorRailText     = s.Hex("#E8F1F8")
	colorRailMuted    = s.Hex("#7E95AA")
	colorSidebarBg    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#17212B"))
	colorChatBg       = s.LightDark(s.Hex("#E7EBF0"), s.Hex("#0E1621"))
	colorHeaderBg     = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#17212B"))
	colorBubbleOut    = s.LightDark(s.Hex("#EFFDDE"), s.Hex("#2B5278"))
	colorBubbleIn     = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#182533"))
	colorBubbleText   = s.LightDark(s.Hex("#111827"), s.Hex("#F3F4F6"))
	colorBubbleMuted  = s.LightDark(s.Hex("#64748B"), s.Hex("#93A5B8"))
	colorRowHover     = s.LightDark(s.Hex("#F1F5F9"), s.Hex("#202B36"))
	colorRowSelected  = s.LightDark(s.Hex("#E3F2FD"), s.Hex("#2B5278"))
	colorOnline       = s.Hex("#22C55E")
	colorSyncing      = s.Hex("#F59E0B")
	colorSleeping     = s.Hex("#64748B")
	colorDangerBg     = s.LightDark(s.Hex("#FEE2E2"), s.Hex("#451A1A"))
	colorInfoBannerBg = s.LightDark(s.Hex("#E0F2FE"), s.Hex("#16324A"))
)

var (
	styleRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorChatBg),
	)
	styleRail = s.Of(
		s.Width(68),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Background(colorRailBg),
		s.BorderColor(colorRailBorder),
		s.BorderWidth(s.Pad(0, 1, 0, 0)),
		s.PaddingY(12),
		s.Align(s.Center),
		s.Gap(10),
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
	styleComposerBar = s.Of(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Background(colorHeaderBg),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(1, 0, 0, 0)),
		s.Padding(12, 16),
		s.Align(s.Center),
		s.Gap(10),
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
