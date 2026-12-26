package tgview

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Apple macOS Telegram inspired semantic palette — adapts seamlessly across light/dark modes
// and harmonizes with both OS-level Vibrancy (Windows 11 Acrylic / macOS Vibrancy) and GPU Liquid Glass.
var (
	// Apple system accent blue (macOS Telegram native tone).
	colorBrand      = s.LightDark(s.Hex("#007AFF"), s.Hex("#0A84FF"))
	colorBrandHover = s.LightDark(s.Hex("#0066D6"), s.Hex("#3399FF"))

	// Frosted glass washes & translucent surfaces.
	colorSidebarVibrantBg  = s.LightDark(s.RGBA(252, 253, 255, 0.64), s.RGBA(20, 26, 36, 0.64))
	colorSidebarFallbackBg = s.LightDark(s.RGBA(248, 250, 254, 0.74), s.RGBA(22, 29, 40, 0.78))
	colorSidebarBg         = s.LightDark(s.RGBA(250, 252, 255, 0.88), s.RGBA(24, 31, 43, 0.90))
	colorSidebarDivider    = s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(255, 255, 255, 0.055))
	colorChatBg            = s.LightDark(s.Hex("#E3ECF0"), s.Hex("#0D1522"))

	// Frosted structural bar tints (drawn over glass.Blur).
	colorHeaderBg         = s.LightDark(s.RGBA(255, 255, 255, 0.68), s.RGBA(22, 30, 42, 0.68))
	colorSubBarBg         = s.LightDark(s.RGBA(252, 254, 255, 0.72), s.RGBA(24, 33, 46, 0.74))
	colorComposerBarBg    = s.LightDark(s.RGBA(255, 255, 255, 0.58), s.RGBA(20, 28, 40, 0.60))
	colorInfoDrawerBg     = s.LightDark(s.RGBA(252, 254, 255, 0.74), s.RGBA(20, 28, 40, 0.76))
	colorGlassHairline    = s.LightDark(s.RGBA(15, 23, 42, 0.075), s.RGBA(255, 255, 255, 0.09))
	colorGlassSpecularTop = s.LightDark(s.RGBA(255, 255, 255, 0.72), s.RGBA(255, 255, 255, 0.12))

	// Translucent macOS Telegram chat bubbles.
	colorBubbleIn       = s.LightDark(s.RGBA(255, 255, 255, 0.88), s.RGBA(30, 41, 56, 0.84))
	colorBubbleInBorder = s.LightDark(s.RGBA(255, 255, 255, 0.92), s.RGBA(255, 255, 255, 0.09))
	// Airy macOS Telegram Day blue-tint outgoing bubble in Light mode; deep translucent sapphire in Dark mode.
	colorBubbleOut       = s.LightDark(s.RGBA(219, 240, 255, 0.92), s.RGBA(30, 92, 154, 0.88))
	colorBubbleOutBorder = s.LightDark(s.RGBA(186, 224, 255, 0.85), s.RGBA(96, 165, 250, 0.24))
	colorBubbleText      = s.LightDark(s.Hex("#0F172A"), s.Hex("#F3F6FA"))
	colorBubbleMuted     = s.LightDark(s.Hex("#64748B"), s.Hex("#9AA8BC"))

	// Inset rounded dialog rows (high contrast dark ink on frosted Apple-blue tint in light mode).
	colorRowHover         = s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(255, 255, 255, 0.07))
	colorRowSelected      = s.LightDark(s.RGBA(0, 122, 255, 0.15), s.RGBA(10, 132, 255, 0.28))
	colorRowSelectedRing  = s.LightDark(s.RGBA(0, 122, 255, 0.24), s.RGBA(96, 165, 250, 0.34))
	colorRowSelectedText  = s.LightDark(s.Hex("#0F172A"), s.Hex("#FFFFFF"))
	colorRowSelectedMuted = s.LightDark(s.Hex("#334155"), s.Hex("#D8E6F8"))

	// Status & semantic accents (Apple system colors).
	colorOnline       = s.LightDark(s.Hex("#34C759"), s.Hex("#30D158"))
	colorSyncing      = s.LightDark(s.Hex("#FF9500"), s.Hex("#FF9F0A"))
	colorSleeping     = s.LightDark(s.Hex("#8E8E93"), s.Hex("#636366"))
	colorDangerBg     = s.LightDark(s.RGBA(255, 59, 48, 0.12), s.RGBA(255, 69, 58, 0.22))
	colorInfoBannerBg = s.LightDark(s.RGBA(0, 122, 255, 0.12), s.RGBA(10, 132, 255, 0.20))

	// Liquid Glass composer controls.
	colorComposerPillBg      = s.LightDark(s.RGBA(255, 255, 255, 0.72), s.RGBA(28, 38, 52, 0.72))
	colorComposerPillHover   = s.LightDark(s.RGBA(255, 255, 255, 0.90), s.RGBA(40, 52, 70, 0.85))
	colorComposerPillBorder  = s.LightDark(s.RGBA(255, 255, 255, 0.85), s.RGBA(255, 255, 255, 0.14))
	colorComposerFocusBorder = s.LightDark(s.RGBA(0, 122, 255, 0.55), s.RGBA(10, 132, 255, 0.65))
	colorComposerIcon        = s.LightDark(s.Hex("#334155"), s.Hex("#E2E8F0"))
	colorComposerPlaceholder = s.LightDark(s.Hex("#8E9AAF"), s.Hex("#7E8FA6"))

	// Grouped Apple card inside Info / Settings sheets.
	colorGroupedCardBg     = s.LightDark(s.RGBA(255, 255, 255, 0.58), s.RGBA(255, 255, 255, 0.06))
	colorGroupedCardBorder = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.08))

	// macOS Telegram sidebar pill search box & flat underline folder tabs.
	colorSearchPillBg          = s.LightDark(s.RGBA(255, 255, 255, 0.94), s.RGBA(255, 255, 255, 0.08))
	colorSearchPillBorder      = s.LightDark(s.RGBA(15, 23, 42, 0.11), s.RGBA(255, 255, 255, 0.13))
	colorSearchPillIcon        = s.LightDark(s.Hex("#9AAEC4"), s.Hex("#7E8FA6"))
	colorSearchPillPlaceholder = s.LightDark(s.Hex("#8E9299"), s.Hex("#7E8FA6"))
	colorTabInactive           = s.LightDark(s.Hex("#8E8E93"), s.Hex("#8E9DB2"))
	colorTabBadgeBg            = s.LightDark(s.Hex("#2481CC"), s.Hex("#0A84FF"))
	colorTabBadgeMutedBg       = s.LightDark(s.Hex("#B8C0CC"), s.Hex("#475569"))
	colorArchiveAvatarBg       = s.LightDark(s.Hex("#9AA5B4"), s.Hex("#4B5565"))
	colorContextMenuBg         = s.LightDark(s.RGBA(252, 253, 255, 0.96), s.RGBA(28, 37, 51, 0.96))
	colorContextMenuBorder     = s.LightDark(s.RGBA(15, 23, 42, 0.10), s.RGBA(255, 255, 255, 0.14))
)

// Reusable Apple Liquid Glass & frosted backdrop materials.
var (
	glassMatPopover = glass.Glass{
		Style:   glass.Regular,
		Clarity: 0.12,
	}
	// glassMatPopoverVibrant compensates for premultiplied alpha over OS-vibrant sidebars so the
	// Account Switcher popover matches the exact creamy Liquid Glass appearance of the Bot Command Menu.
	glassMatPopoverVibrant = glass.Glass{
		Style:   glass.Regular,
		Tint:    s.LightDark(s.RGBA(250, 252, 255, 0.58), s.RGBA(24, 33, 46, 0.50)),
		Clarity: 0.12,
	}
	glassMatPill = glass.Glass{
		Style:   glass.Regular,
		Clarity: 0.22,
	}
	glassMatCircleBtn = glass.Glass{
		Style:       glass.Regular,
		Interactive: true,
		Clarity:     0.18,
	}
	glassMatAccentBtn = glass.Glass{
		Style:       glass.Regular,
		Tint:        s.LightDark(s.RGBA(0, 122, 255, 0.86), s.RGBA(10, 132, 255, 0.88)),
		Interactive: true,
	}
	glassMatDangerBtn = glass.Glass{
		Style:       glass.Regular,
		Tint:        s.LightDark(s.RGBA(255, 59, 48, 0.16), s.RGBA(255, 69, 58, 0.26)),
		Interactive: true,
		Clarity:     0.20,
	}
	glassMatInlineBtn = glass.Glass{
		Style:       glass.Regular,
		Interactive: true,
		Clarity:     0.32,
	}
	glassMatMediaClear = glass.Glass{
		Style:       glass.Clear,
		Interactive: true,
	}
	glassBlurHeader  = glass.Blur{Radius: 22}
	glassBlurSidebar = glass.Blur{Radius: 26}
	glassBlurPanel   = glass.Blur{Radius: 18}
)

// Multi-layered Apple elevation shadows.
var (
	shadowBubble = s.Shadow(
		s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(0, 0, 0, 0.24))},
		s.BoxShadow{Y: 4, Blur: 14, Color: s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(0, 0, 0, 0.18))},
	)
	shadowGlassControl = s.Shadow(
		s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(0, 0, 0, 0.28))},
		s.BoxShadow{Y: 6, Blur: 18, Color: s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(0, 0, 0, 0.22))},
	)
	shadowFloatingPanel = s.Shadow(
		s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(0, 0, 0, 0.35))},
		s.BoxShadow{Y: 14, Blur: 36, Color: s.LightDark(s.RGBA(15, 23, 42, 0.14), s.RGBA(0, 0, 0, 0.48))},
	)
	shadowSelectedPill = s.Shadow(
		s.BoxShadow{Y: 1, Blur: 3, Color: s.LightDark(s.RGBA(0, 122, 255, 0.08), s.RGBA(0, 0, 0, 0.25))},
	)
)

// appleLightTheme and appleDarkTheme customize MyGo's native controls (SearchField, Segmented, Buttons, Scrollbars)
// to match macOS Telegram's refined Apple HIG aesthetic.
func appleLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#EEF3F8")
	t.Surface = s.RGBA(255, 255, 255, 0.72)
	t.SurfaceHover = s.RGBA(15, 23, 42, 0.06)
	t.SurfacePressed = s.RGBA(15, 23, 42, 0.11)
	t.Border = s.RGBA(15, 23, 42, 0.09)
	t.BorderStrong = s.RGBA(15, 23, 42, 0.18)
	t.Text = s.Hex("#0F172A")
	t.TextMuted = s.Hex("#64748B")
	t.Accent = s.Hex("#007AFF")
	t.AccentHover = s.Hex("#0066D6")
	t.AccentPressed = s.Hex("#0055B3")
	t.AccentText = s.Hex("#FFFFFF")
	t.Danger = s.Hex("#FF3B30")
	t.Warning = s.Hex("#FF9500")
	t.Success = s.Hex("#34C759")
	t.Selection = s.RGBA(0, 122, 255, 0.22)
	t.Focus = s.RGBA(0, 122, 255, 0.55)
	t.Radius = 9
	t.Scrollbar = s.RGBA(15, 23, 42, 0.22)
	t.ScrollbarWidth = 5
	return t
}

func appleDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = s.Hex("#0D1420")
	t.Surface = s.RGBA(255, 255, 255, 0.08)
	t.SurfaceHover = s.RGBA(255, 255, 255, 0.12)
	t.SurfacePressed = s.RGBA(255, 255, 255, 0.17)
	t.Border = s.RGBA(255, 255, 255, 0.10)
	t.BorderStrong = s.RGBA(255, 255, 255, 0.20)
	t.Text = s.Hex("#F3F6FA")
	t.TextMuted = s.Hex("#8E9DB2")
	t.Accent = s.Hex("#0A84FF")
	t.AccentHover = s.Hex("#3399FF")
	t.AccentPressed = s.Hex("#0071E3")
	t.AccentText = s.Hex("#FFFFFF")
	t.Danger = s.Hex("#FF453A")
	t.Warning = s.Hex("#FF9F0A")
	t.Success = s.Hex("#30D158")
	t.Selection = s.RGBA(10, 132, 255, 0.34)
	t.Focus = s.RGBA(10, 132, 255, 0.65)
	t.Radius = 9
	t.Scrollbar = s.RGBA(255, 255, 255, 0.22)
	t.ScrollbarWidth = 5
	return t
}

// applyFrostedSurface attaches real GPU backdrop blur + subtle translucent frosted tint to structural bars & panels.
func applyFrostedSurface(el ui.Element, blur glass.Blur, tint s.Color, radius float32, topSpecular bool) ui.Element {
	return el.Material(blur).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, tint, radius)
		if topSpecular && r.W > 0 && r.H > 1 {
			p.Line(r.X, r.Y+0.5, r.X+r.W, r.Y+0.5, 1, colorGlassSpecularTop)
		}
	})
}

// drawWindowAmbientBackdrop paints a serene Apple-style multi-stop wallpaper gradient behind the window
// when OS-level vibrancy is unavailable (Windows 10, Linux, or headless testing), so frosted sidebar/sheets always have rich depth.
func drawWindowAmbientBackdrop(p *ui.Painter, r ui.Rect) {
	if p.Theme().Dark {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 145,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: s.Hex("#0B111E"), At: 0},
				{Color: s.Hex("#111D30"), At: 0.52},
				{Color: s.Hex("#0D1827"), At: 1},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.16, Y: 0.18},
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(10, 132, 255, 0.20), At: 0},
				{Color: s.Transparent, At: 0.65},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.85, Y: 0.82},
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(94, 92, 230, 0.18), At: 0},
				{Color: s.Transparent, At: 0.70},
			},
		}, 0)
		return
	}

	p.FillGradient(r, ui.LinearGradient{
		Angle: 140,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#DCEAF5"), At: 0},
			{Color: s.Hex("#E7EEF5"), At: 0.50},
			{Color: s.Hex("#E2EBE4"), At: 1},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.12, Y: 0.16},
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 122, 255, 0.14), At: 0},
			{Color: s.Transparent, At: 0.62},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.86, Y: 0.78},
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(52, 199, 89, 0.12), At: 0},
			{Color: s.Transparent, At: 0.68},
		},
	}, 0)
}

// drawChatWallpaper paints the signature macOS Telegram atmospheric Oklab wallpaper gradient behind the chat stream.
func drawChatWallpaper(p *ui.Painter, r ui.Rect) {
	if p.Theme().Dark {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 155,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(11, 18, 31, 0.90), At: 0},
				{Color: s.RGBA(15, 27, 45, 0.88), At: 0.48},
				{Color: s.RGBA(12, 24, 38, 0.92), At: 1},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.22, Y: 0.22},
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(10, 132, 255, 0.16), At: 0},
				{Color: s.Transparent, At: 0.62},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.78, Y: 0.72},
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(48, 209, 88, 0.09), At: 0},
				{Color: s.Transparent, At: 0.60},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.84, Y: 0.16},
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(94, 92, 230, 0.14), At: 0},
				{Color: s.Transparent, At: 0.55},
			},
		}, 0)
		return
	}

	// macOS Telegram signature sunlit mint-sky-pearl pastel wallpaper.
	p.FillGradient(r, ui.LinearGradient{
		Angle: 145,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(218, 235, 227, 0.92), At: 0},
			{Color: s.RGBA(227, 238, 248, 0.90), At: 0.50},
			{Color: s.RGBA(236, 238, 224, 0.92), At: 1},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.18, Y: 0.20},
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(130, 208, 255, 0.24), At: 0},
			{Color: s.Transparent, At: 0.62},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.80, Y: 0.78},
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(162, 226, 186, 0.24), At: 0},
			{Color: s.Transparent, At: 0.65},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.82, Y: 0.18},
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: s.RGBA(255, 245, 220, 0.34), At: 0},
			{Color: s.Transparent, At: 0.56},
		},
	}, 0)
}

var (
	styleRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)
	styleSidebar = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.BorderColor(colorSidebarDivider),
		s.BorderWidth(s.Pad(0, 1, 0, 0)),
	)
	styleChatPane = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)
	styleHeaderBar = s.Of(
		s.Width(s.Fill),
		s.Height(58),
		s.NoShrink(true),
		s.BorderColor(colorGlassHairline),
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
		s.BorderColor(colorGlassHairline),
		s.BorderWidth(s.Pad(1, 0, 0, 0)),
		s.PaddingX(14),
		s.Align(s.Center),
		s.Gap(10),
	)
	styleComposerCircleBtn = s.Of(
		s.Size(42, 42),
		s.NoShrink(true),
		s.Radius(21),
		s.BorderColor(colorComposerPillBorder),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colorComposerIcon),
		shadowGlassControl,
		s.Hover(s.Background(colorComposerPillHover)),
	)
	styleComposerSendCircleBtn = s.Of(
		s.Size(42, 42),
		s.NoShrink(true),
		s.Radius(21),
		s.BorderColor(s.RGBA(255, 255, 255, 0.28)),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(s.Hex("#FFFFFF")),
		shadowGlassControl,
		s.Hover(s.Background(colorBrandHover)),
	)
	styleComposerPill = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.Height(42),
		s.Radius(21),
		s.BorderColor(colorComposerPillBorder),
		s.BorderWidth(1),
		s.Padding(0, 6, 0, 16),
		s.Align(s.Center),
		s.Gap(6),
		shadowGlassControl,
		s.FocusWithin(s.BorderColor(colorComposerFocusBorder)),
	)
	styleInfoDrawer = s.Of(
		s.Width(284),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.BorderColor(colorGlassHairline),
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
