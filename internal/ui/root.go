package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
)

// RootView builds the main TelegramGO native UI view for a MyGo window (or ui.NewTester).
func RootView(mgr *app.AccountManager) func() {
	return func() {
		ctx := ui.Current()
		mgr.SetDispatcher(ctx)

		// Global Cmd/Ctrl + 1..9 shortcuts for instant multi-account Rail switching.
		digitKeys := []ui.Key{
			ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
			ui.Key6, ui.Key7, ui.Key8, ui.Key9,
		}
		for i, k := range digitKeys {
			idx := i + 1
			ui.Shortcut(ui.Cmd, k, func() {
				mgr.SwitchAccountByIndex(idx)
			})
		}

		hasAccounts := ui.NewMemo(func() bool {
			return len(mgr.State.Accounts.Get()) > 0
		})

		ui.Row().Style(styleRoot).Children(func() {
			ui.Show(hasAccounts, func() {
				// 1. Dedicated leftmost narrow Rail bar (68px).
				accountRail(mgr)

				// 2. Resizable SplitView: dialog sidebar + chat pane (with embedded top-right window controls & info drawer).
				ui.Split(mgr.State.SplitSize, func() {
					dialogSidebar(mgr)
				}, func() {
					chatPane(mgr)
				}).
					Limits(ui.SplitLimits{FirstMin: 240, FirstMax: 440, SecondMin: 360}).
					Style(s.Of(s.Grow(1), s.Height(s.Fill)))
			}, func() {
				// Full-window initial login view when no account is logged in yet.
				ui.Column().Style(s.Of(
					s.Width(s.Fill),
					s.Height(s.Fill),
				)).Children(func() {
					ui.Row().Style(s.Of(
						s.Width(s.Fill),
						s.Height(58),
						s.PaddingX(16),
						s.Align(s.Center),
						s.Justify(s.End),
					)).DragWindow().Children(func() {
						windowControlsPill(mgr)
					})
					ui.Column().Style(s.Of(
						s.Width(s.Fill),
						s.Grow(1),
						s.Align(s.Center),
						s.Justify(s.Center),
					)).Children(func() {
						authCard(mgr, false)
					})
				})
			})
		})

		// Global modals: Add Account & Settings.
		addAccountDialog(mgr)
		settingsDialog(mgr)
	}
}
