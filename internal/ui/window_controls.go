package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
)

var (
	svgChatSearch     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5"/><line x1="12" y1="12" x2="15.5" y2="15.5"/></svg>`))
	svgChatInfo       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.8" width="14" height="12.4" rx="2.2"/><line x1="11.5" y1="2.8" x2="11.5" y2="15.2"/></svg>`))
	svgWindowMinimize = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"><line x1="2" y1="6" x2="10" y2="6"/></svg>`))
	svgWindowMaximize = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"><rect x="2.2" y="2.2" width="7.6" height="7.6" rx="1.2"/></svg>`))
	svgWindowRestore  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"><rect x="2" y="3.8" width="6.2" height="6.2" rx="1"/><path d="M4.2 3.8V2.8A1 1 0 0 1 5.2 1.8H9.2A1 1 0 0 1 10.2 2.8V6.8A1 1 0 0 1 9.2 7.8H8.2"/></svg>`))
	svgWindowClose    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"><line x1="2.5" y1="2.5" x2="9.5" y2="9.5"/><line x1="9.5" y1="2.5" x2="2.5" y2="9.5"/></svg>`))
)

var (
	colorHeaderBtnHover   = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.10))
	colorHeaderBtnPress   = s.LightDark(s.RGBA(15, 23, 42, 0.11), s.RGBA(255, 255, 255, 0.16))
	colorHeaderBtnActive  = s.LightDark(s.RGBA(0, 122, 255, 0.14), s.RGBA(10, 132, 255, 0.24))
	colorWindowCloseHover = s.LightDark(s.Hex("#FF3B30"), s.Hex("#FF453A"))
	colorWindowClosePress = s.LightDark(s.Hex("#D92D20"), s.Hex("#E0332A"))

	styleHeaderIconBtn = s.Of(
		s.Size(32, 32),
		s.NoShrink(true),
		s.Radius(9),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colorBubbleText),
		s.Hover(s.Background(colorHeaderBtnHover)),
		s.Pressed(s.Background(colorHeaderBtnPress)),
	)

	styleWindowCloseBtn = s.Of(
		s.Size(34, 32),
		s.NoShrink(true),
		s.Radius(9),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colorBubbleText),
		s.Hover(s.Of(
			s.Background(colorWindowCloseHover),
			s.TextColor(s.Hex("#FFFFFF")),
		)),
		s.Pressed(s.Of(
			s.Background(colorWindowClosePress),
			s.TextColor(s.Hex("#FFFFFF")),
		)),
	)
)

// windowControls renders unboxed minimize, maximize/restore, and close buttons
// placed inline at the top-right corner of the window without any outer pill wrapper.
func windowControls(mgr *app.AccountManager) {
	ui.Row().
		Style(s.Of(s.NoShrink(true), s.Align(s.Center), s.Gap(2))).
		Children(func() {
			// Minimize button.
			ui.ButtonBase().
				Label("最小化窗口").
				Tooltip("最小化").
				Style(s.Of(styleHeaderIconBtn, s.Width(34))).
				OnClick(func() {
					mgr.MinimizeWindow()
				}).
				Children(func() {
					ui.Icon(svgWindowMinimize).Style(s.Size(12, 12))
				})

			// Maximize / Restore button (marked with MaximizeButton for Windows 11 Snap Layouts).
			ui.ButtonBase().
				Label("最大化窗口").
				Tooltip(func() string {
					if mgr.State.WindowMaximized.Get() {
						return "还原窗口"
					}
					return "最大化"
				}).
				Style(s.Of(styleHeaderIconBtn, s.Width(34))).
				MaximizeButton().
				OnClick(func() {
					mgr.ToggleMaximizeWindow()
				}).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if mgr.State.WindowMaximized.Get() {
							return svgWindowRestore
						}
						return svgWindowMaximize
					}).Style(s.Size(12, 12))
				})

			// Close button.
			ui.ButtonBase().
				Label("关闭窗口").
				Tooltip("关闭").
				Style(styleWindowCloseBtn).
				OnClick(func() {
					mgr.RequestCloseWindow()
				}).
				Children(func() {
					ui.Icon(svgWindowClose).Style(s.Size(12, 12))
				})
		})
}
