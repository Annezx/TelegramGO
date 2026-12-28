package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// RootView builds the main TelegramGO native UI view for a MyGo window (or ui.NewTester).
func RootView(mgr *app.AccountManager) func() {
	return func() {
		ctx := ui.Current()
		mgr.SetDispatcher(ctx)

		lightTheme := appleLightTheme()
		darkTheme := appleDarkTheme()
		ui.Watch(mgr.State.ThemeMode.Get, func(mode, _ domain.ThemeMode) {
			switch mode {
			case domain.ThemeLight:
				ctx.SetTheme(lightTheme)
			case domain.ThemeDark:
				ctx.SetTheme(darkTheme)
			default:
				ctx.SetThemes(lightTheme, darkTheme)
			}
		})

		// Let OS Vibrancy (Windows 11 Acrylic / macOS Vibrancy) show through wherever views are translucent.
		vibrant := ctx.Vibrancy()
		ctx.Root().Style(s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return s.Background(s.Transparent)
			}
			return s.Attr{}
		}))

		// Global Cmd/Ctrl + 1..9 shortcuts for instant multi-account switching.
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
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyA, func() {
			mgr.OpenAddAccountModal()
		})

		hasAccounts := ui.NewMemo(func() bool {
			return len(mgr.State.Accounts.Get()) > 0
		})

		ui.Row().
			Style(styleRoot).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if !vibrant.Peek() {
					drawWindowAmbientBackdrop(p, r)
				}
			}).
			Children(func() {
				ui.Show(hasAccounts, func() {
					// Resizable SplitView: frosted translucent sidebar + atmospheric chat pane with seamless hairline join.
					ui.Split(mgr.State.SplitSize, func() {
						dialogSidebar(mgr)
					}, func() {
						chatPane(mgr)
					}).
						Gap(0).
						Limits(ui.SplitLimits{FirstMin: 260, FirstMax: 440, SecondMin: 360}).
						Style(s.Of(s.Grow(1), s.Height(s.Fill)))
				}, func() {
					// Full-window initial login view with atmospheric Apple wallpaper behind the glass auth card.
					ui.Column().
						Style(s.Of(
							s.Width(s.Fill),
							s.Height(s.Fill),
						)).
						Draw(drawChatWallpaper).
						Children(func() {
							ui.Row().Style(s.Of(
								s.Width(s.Fill),
								s.Height(58),
								s.Padding(0, 10, 0, 16),
								s.Align(s.Center),
								s.Justify(s.End),
							)).DragWindow().Children(func() {
								windowControls(mgr)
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

		// Global modals: Add Account, Settings, Close Confirmation, Image/Video Lightbox, Invite Preview & Bot Alert.
		addAccountDialog(mgr)
		settingsDialog(mgr)
		closeConfirmDialog(mgr)
		imageLightboxDialog(mgr)
		invitePreviewDialog(mgr)
		botAlertDialog(mgr)
	}
}
