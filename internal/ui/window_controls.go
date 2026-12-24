package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
)

var (
	svgWindowMinimize = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"><line x1="2" y1="6" x2="10" y2="6"/></svg>`))
	svgWindowMaximize = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"><rect x="2.2" y="2.2" width="7.6" height="7.6" rx="1.2"/></svg>`))
	svgWindowRestore  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"><rect x="2" y="3.8" width="6.2" height="6.2" rx="1"/><path d="M4.2 3.8V2.8A1 1 0 0 1 5.2 1.8H9.2A1 1 0 0 1 10.2 2.8V6.8A1 1 0 0 1 9.2 7.8H8.2"/></svg>`))
	svgWindowClose    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"><line x1="2.5" y1="2.5" x2="9.5" y2="9.5"/><line x1="9.5" y1="2.5" x2="2.5" y2="9.5"/></svg>`))
)

var (
	colorWindowPillBg     = s.LightDark(s.Hex("#F3F6F9"), s.Hex("#202B36"))
	colorWindowPillBorder = s.LightDark(s.Hex("#DCE3EA"), s.Hex("#2E3D4D"))
	colorWindowBtnHover   = s.LightDark(s.Hex("#E4EBF2"), s.Hex("#2B3A4A"))
	colorWindowBtnPress   = s.LightDark(s.Hex("#D5E0EB"), s.Hex("#34465A"))
	colorWindowCloseHover = s.Hex("#E81123")
	colorWindowClosePress = s.Hex("#C50F1F")

	styleWindowControlsPill = s.Of(
		s.NoShrink(true),
		s.Radius(10),
		s.Background(colorWindowPillBg),
		s.BorderColor(colorWindowPillBorder),
		s.BorderWidth(1),
		s.Padding(3),
		s.Gap(2),
		s.Align(s.Center),
	)

	styleWindowControlBtn = s.Of(
		s.Size(32, 26),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colorBubbleText),
		s.Hover(s.Background(colorWindowBtnHover)),
		s.Pressed(s.Background(colorWindowBtnPress)),
	)

	styleWindowCloseBtn = s.Of(
		s.Size(32, 26),
		s.Radius(7),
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

// windowControlsPill renders the minimize, maximize/restore, and close buttons
// inside a rounded rectangle container embedded in the top-right corner of the chat area.
func windowControlsPill(mgr *app.AccountManager) {
	ui.Row().
		Style(styleWindowControlsPill).
		Label("窗口控制栏").
		Children(func() {
			// Minimize button.
			ui.ButtonBase().
				Label("最小化窗口").
				Tooltip("最小化").
				Style(styleWindowControlBtn).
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
				Style(styleWindowControlBtn).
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
					mgr.CloseWindow()
				}).
				Children(func() {
					ui.Icon(svgWindowClose).Style(s.Size(12, 12))
				})
		})
}
