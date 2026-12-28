package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
)

// closeConfirmDialog asks the user whether clicking the window close button should exit
// TelegramGO completely or minimize the window to the system tray (with an optional
// "remember minimize to tray" toggle).
func closeConfirmDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.ShowCloseConfirm, func(panel ui.Element) {
		rememberToTray := ui.NewSignal(false)

		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(420),
				s.Padding(22),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(14),
			))

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Text("关闭 TelegramGO").Style(s.Of(
				s.FontSize(16),
				s.FontWeight(s.Bold),
				s.Grow(1),
			))
			ui.ButtonBase().
				Label("取消关闭弹窗").
				Tooltip("取消").
				Style(s.Of(
					s.Size(28, 28),
					s.NoShrink(true),
					s.Radius(14),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Of(
						s.Background(colorHeaderBtnHover),
						s.TextColor(s.Palette.Text),
					)),
					s.Pressed(s.Background(colorHeaderBtnPress)),
				)).
				OnClick(func() {
					mgr.CancelCloseConfirm()
				}).
				Children(func() {
					ui.Icon(svgWindowClose).Style(s.Size(12, 12))
				})
		})

		ui.Text("请选择直接退出程序，还是最小化到系统托盘继续在后台接收新消息。").Style(s.Of(
			s.FontSize(13),
			s.TextColor(s.Palette.TextMuted),
		))

		ui.Checkbox(rememberToTray, "以后默认最小化到托盘，不再提示").
			Label("记住默认最小化到托盘")

		ui.Divider()

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(8))).Children(func() {
			ui.Button("取消").
				Label("取消关闭").
				OnClick(func() {
					mgr.CancelCloseConfirm()
				})
			ui.Button("退出程序").
				Label("确认退出程序").
				Style(s.TextColor(s.Palette.Danger)).
				OnClick(func() {
					mgr.ConfirmQuitApp()
				})
			ui.PrimaryButton("最小化到托盘").
				Label("确认最小化到托盘").
				OnClick(func() {
					mgr.ConfirmMinimizeToTray(rememberToTray.Peek())
				})
		})
	})
}
