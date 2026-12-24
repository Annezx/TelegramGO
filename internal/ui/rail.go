package tgview

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// accountRail renders the dedicated leftmost narrow Rail bar (68px) for instant
// multi-account switching under the Active-Only Keep-Alive policy.
func accountRail(mgr *app.AccountManager) {
	isSelected := ui.NewSelector(mgr.State.ActiveAccountID)

	ui.Column().Style(styleRail).Label("账号切换栏").Children(func() {
		// App brand badge at top of Rail (draggable handle).
		ui.Box().Style(s.Of(
			s.Size(40, 40),
			s.Radius(12),
			s.Background(colorBrand),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).DragWindow().Tooltip("TelegramGO · 纯 Go 多账号客户端").Children(func() {
			ui.Text("TG").Style(s.Of(
				s.TextColor(s.Hex("#FFFFFF")),
				s.FontSize(15),
				s.FontWeight(s.Bold),
			))
		})

		ui.Box().Style(s.Of(
			s.Width(32),
			s.Height(1),
			s.Background(colorRailBorder),
			s.MarginY(2),
		))

		// Logged-in accounts vertical rail.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(10),
		)).Children(func() {
			ui.For(mgr.State.Accounts, func(a domain.AccountProfile) domain.AccountID {
				return a.ID
			}, func(acc domain.AccountProfile) {
				accountRailItem(mgr, acc, isSelected)
			})
		})

		// Add account "+" button.
		ui.ButtonBase().
			Label("添加账号").
			Tooltip("添加新的 Telegram 账号").
			Style(s.Of(
				s.Size(42, 42),
				s.Radius(21),
				s.Background(s.Hex("#243447")),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Hover(s.Background(colorBrandHover)),
			)).
			OnClick(func() {
				mgr.OpenAddAccountModal()
			}).
			Children(func() {
				ui.Text("+").Style(s.Of(
					s.TextColor(colorRailText),
					s.FontSize(22),
					s.FontWeight(s.Medium),
				))
			})

		ui.Spacer()

		// Theme toggle button.
		ui.ButtonBase().
			Label("切换主题").
			Tooltip("切换浅色 / 深色主题").
			Style(s.Of(
				s.Size(38, 38),
				s.Radius(10),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Hover(s.Background(s.Hex("#243447"))),
			)).
			OnClick(func() {
				mgr.ToggleDarkMode()
			}).
			Children(func() {
				ui.Text(func() string {
					if mgr.State.DarkMode.Get() {
						return "☀"
					}
					return "☾"
				}).Style(s.Of(s.TextColor(colorRailText), s.FontSize(17)))
			})

		// Settings / Proxy button.
		ui.ButtonBase().
			Label("设置").
			Tooltip("API 凭证、代理与多账号设置").
			Style(s.Of(
				s.Size(38, 38),
				s.Radius(10),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Hover(s.Background(s.Hex("#243447"))),
			)).
			OnClick(func() {
				mgr.State.SettingsMessage.Set("")
				mgr.State.ShowSettings.Set(true)
			}).
			Children(func() {
				ui.Text("⚙").Style(s.Of(s.TextColor(colorRailText), s.FontSize(17)))
			})
	})
}

func accountRailItem(mgr *app.AccountManager, acc domain.AccountProfile, isSelected *ui.Selector[domain.AccountID]) {
	id := acc.ID
	avatarBg := parseHexOrBrand(acc.AvatarColor)
	statusLabel := connectionLabel(acc.Connection)
	tip := fmt.Sprintf("%s (%s) · %s", acc.DisplayName(), formatUsername(acc.Username), statusLabel)

	ui.Row().
		Style(s.Of(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(4),
		)).
		Children(func() {
			// Left active indicator pill.
			ui.Box().Style(s.Of(
				s.Width(4),
				s.Radius(2),
				s.Dynamic(func() s.Attr {
					if isSelected.Is(id) {
						return s.Of(s.Height(28), s.Background(colorBrand))
					}
					return s.Of(s.Height(8), s.Background(s.Transparent))
				}),
			))

			// Account avatar button with status dot and unread pill.
			ui.ButtonBase().
				Label(acc.DisplayName()).
				Tooltip(tip).
				Style(s.Of(
					s.Size(44, 44),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(avatarBg),
					s.Dynamic(func() s.Attr {
						if isSelected.Is(id) {
							return s.Of(
								s.Radius(14),
								s.BorderColor(s.Hex("#FFFFFF")),
								s.BorderWidth(2),
								s.Opacity(1.0),
							)
						}
						return s.Of(
							s.Radius(22),
							s.Opacity(0.75),
							s.Hover(s.Of(s.Radius(16), s.Opacity(1.0))),
						)
					}),
				)).
				OnClick(func() {
					mgr.SwitchAccount(id)
				}).
				ContextMenu(func(m *ui.Menu) {
					m.Item("切换到 " + acc.DisplayName()).OnClick(func() {
						mgr.SwitchAccount(id)
					})
					m.Separator()
					m.Item("退出并移除此账号").Danger().OnClick(func() {
						mgr.LogoutAccount(id)
					})
				}).
				Children(func() {
					ui.Column().Style(s.Of(s.Align(s.Center), s.Justify(s.Center), s.Gap(2))).Children(func() {
						ui.Text(acc.Initials()).Style(s.Of(
							s.TextColor(s.Hex("#FFFFFF")),
							s.FontSize(14),
							s.FontWeight(s.Bold),
						))
						// Connection state dot (green=online, amber=syncing, gray=sleeping).
						ui.Box().Style(s.Of(
							s.Size(6, 6),
							s.Radius(3),
							s.Background(connectionDotColor(acc.Connection)),
						))
					})
				})

			// Small unread indicator dot/number on right edge when unread > 0.
			if acc.LastUnread > 0 {
				ui.Box().Style(s.Of(
					s.Size(6, 6),
					s.Radius(3),
					s.Background(colorBrand),
				))
			} else {
				ui.Box().Style(s.Size(6, 6))
			}
		})
}

func connectionDotColor(st domain.ConnectionState) s.Color {
	switch st {
	case domain.ConnConnected:
		return colorOnline
	case domain.ConnConnecting, domain.ConnSyncing:
		return colorSyncing
	case domain.ConnError:
		return s.Palette.Danger
	default:
		return colorSleeping
	}
}

func connectionLabel(st domain.ConnectionState) string {
	switch st {
	case domain.ConnConnected:
		return "活跃在线"
	case domain.ConnConnecting:
		return "连接中"
	case domain.ConnSyncing:
		return "增量同步中"
	case domain.ConnSleeping:
		return "休眠（仅活跃保活）"
	case domain.ConnError:
		return "连接异常"
	default:
		return "未连接"
	}
}

func formatUsername(u string) string {
	if u == "" {
		return "未设置用户名"
	}
	return "@" + u
}
