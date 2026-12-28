package tgview

import (
	"fmt"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgChevronUpDown = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M5 6.2L8 3.2L11 6.2"/><path d="M5 9.8L8 12.8L11 9.8"/></svg>`))
	svgSettingsGear  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="10" cy="10" r="2.8"/><path d="M16.2 12.2a1.3 1.3 0 0 0 .26 1.43l.05.05a1.58 1.58 0 1 1-2.24 2.24l-.05-.05a1.3 1.3 0 0 0-1.43-.26 1.3 1.3 0 0 0-.79 1.19v.14a1.58 1.58 0 0 1-3.16 0v-.07a1.3 1.3 0 0 0-.85-1.19 1.3 1.3 0 0 0-1.43.26l-.05.05a1.58 1.58 0 1 1-2.24-2.24l.05-.05a1.3 1.3 0 0 0 .26-1.43 1.3 1.3 0 0 0-1.19-.79h-.14a1.58 1.58 0 0 1 0-3.16h.07a1.3 1.3 0 0 0 1.19-.85 1.3 1.3 0 0 0-.26-1.43l-.05-.05a1.58 1.58 0 1 1 2.24-2.24l.05.05a1.3 1.3 0 0 0 1.43.26h.06a1.3 1.3 0 0 0 .79-1.19v-.14a1.58 1.58 0 0 1 3.16 0v.07a1.3 1.3 0 0 0 .79 1.19 1.3 1.3 0 0 0 1.43-.26l.05-.05a1.58 1.58 0 1 1 2.24 2.24l-.05.05a1.3 1.3 0 0 0-.26 1.43v.06a1.3 1.3 0 0 0 1.19.79h.14a1.58 1.58 0 0 1 0 3.16h-.07a1.3 1.3 0 0 0-1.19.79z"/></svg>`))
	svgCheckmark     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 8.5L6.5 11.8L12.8 4.6"/></svg>`))
	svgUserPlus      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="10.5" cy="7" r="3.2"/><path d="M5.5 16c0-2.6 2.2-4.4 5-4.4s5 1.8 5 4.4"/><line x1="3.5" y1="10.5" x2="3.5" y2="14.5"/><line x1="1.5" y1="12.5" x2="5.5" y2="12.5"/></svg>`))
)

var (
	colorAccountBarBg     = s.LightDark(s.RGBA(255, 255, 255, 0.44), s.RGBA(18, 25, 36, 0.48))
	colorPopoverBg        = s.LightDark(s.RGBA(255, 255, 255, 0.84), s.RGBA(26, 33, 44, 0.86))
	colorPopoverBorder    = s.LightDark(s.RGBA(255, 255, 255, 0.78), s.RGBA(255, 255, 255, 0.14))
	colorPopoverRowHover  = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.08))
	colorPopoverSelected  = s.LightDark(s.RGBA(0, 122, 255, 0.14), s.RGBA(10, 132, 255, 0.24))
	colorUnreadPillBg     = s.LightDark(s.Hex("#007AFF"), s.Hex("#0A84FF"))
	colorShortcutText     = s.LightDark(s.Hex("#8E9AAF"), s.Hex("#768399"))
	colorSettingsBtnHover = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.10))
)

// accountBottomBar renders the compact frosted account switcher dock at the bottom of the dialog sidebar,
// with an upward Apple Liquid Glass Popover listing all logged-in accounts and an "添加账号…" action.
func accountBottomBar(mgr *app.AccountManager) {
	popoverOpen := ui.NewSignal(false)

	activeProfile := ui.NewMemo(func() domain.AccountProfile {
		id := mgr.State.ActiveAccountID.Get()
		for _, a := range mgr.State.Accounts.Get() {
			if a.ID == id {
				return a
			}
		}
		return domain.AccountProfile{FirstName: "TelegramGO"}
	})

	vibrant := ui.Current().Vibrancy()
	var switchAnchor ui.Element
	bar := ui.Row().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(bottomBarHeight),
			s.NoShrink(true),
			s.BorderColor(colorGlassHairline),
			s.BorderWidth(s.Pad(1, 0, 0, 0)),
			s.Padding(8, 10),
			s.Align(s.Center),
			s.Gap(6),
		)).
		Label("账号切换栏")
	applyFrostedSurface(bar, glassBlurPanel, colorAccountBarBg, 0, true).
		Children(func() {
			// Main clickable active-account summary button (toggles upward popover).
			ui.ButtonBase().
				Ref(&switchAnchor).
				Label("切换账号").
				Tooltip("点击展开账号列表").
				Style(s.Of(
					s.Grow(1),
					s.MinWidth(0),
					s.Height(46),
					s.Radius(11),
					s.PaddingX(8),
					s.Align(s.Center),
					s.Gap(10),
					s.Hover(s.Background(colorPopoverRowHover)),
				)).
				OnClick(func() {
					popoverOpen.Set(!popoverOpen.Peek())
				}).
				Children(func() {
					// Circular avatar for active account (real profile photo when cached, initials fallback otherwise).
					ui.Dynamic(func() {
						accountAvatar(mgr, activeProfile.Get(), 36, 13)
					})

					// Display name + phone subtitle.
					ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
						ui.Text(func() string {
							return activeProfile.Get().DisplayName()
						}).Style(s.Of(
							s.FontSize(13),
							s.FontWeight(s.Semibold),
							s.SingleLine(true),
							s.Ellipsis("…"),
						))
						ui.Text(func() string {
							return accountSubtitle(activeProfile.Get())
						}).Style(s.Of(
							s.FontSize(11),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
							s.Ellipsis("…"),
						))
					})

					// Unread pill if active account has unread messages.
					ui.Show(func() bool {
						return activeProfile.Get().LastUnread > 0
					}, func() {
						unreadPill(func() int { return activeProfile.Get().LastUnread })
					})

					// Up/Down chevron indicator.
					ui.Icon(svgChevronUpDown).Style(s.Of(
						s.Size(15, 15),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					))
				})

			// Settings gear icon button on the far right.
			ui.ButtonBase().
				Label("设置").
				Tooltip("API 凭证、代理与主题设置").
				Style(s.Of(
					s.Size(36, 36),
					s.NoShrink(true),
					s.Radius(11),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Of(
						s.Background(colorSettingsBtnHover),
						s.TextColor(colorBubbleText),
					)),
				)).
				OnClick(func() {
					popoverOpen.Set(false)
					mgr.State.SettingsMessage.Set("")
					mgr.State.ShowSettings.Set(true)
				}).
				Children(func() {
					ui.Icon(svgSettingsGear).Style(s.Size(18, 18))
				})
		})

	// Upward Apple Liquid Glass Popover matching the exact translucency, padding, and silhouette of the Bot Command Menu.
	ui.Popover(switchAnchor, popoverOpen, func(panel ui.Element) {
		panel.
			MaterialFunc(func() ui.Material {
				if vibrant.Get() {
					return glassMatPopoverVibrant
				}
				return glassMatPopover
			}).
			Style(s.Of(
				s.Width(292),
				s.Radius(16),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Padding(10),
				s.Gap(6),
			))

		accountPopoverContent(mgr, popoverOpen)
	}, ui.Placement{
		Side:       ui.SideTop,
		Align:      s.Start,
		Offset:     10,
		EdgeMargin: 10,
	})
}

func accountPopoverContent(mgr *app.AccountManager, popoverOpen *ui.Signal[bool]) {
	isSelected := ui.NewSelector(mgr.State.ActiveAccountID)

	// Header row: "账号列表" + "N 个账号" (matching Bot Command Menu typography).
	ui.Row().Style(s.Of(
		s.Width(s.Fill),
		s.Padding(2, 6, 4, 6),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
	)).Children(func() {
		ui.Text("账号列表").Style(s.Of(
			s.FontSize(13),
			s.FontWeight(s.Bold),
		))
		ui.Text(func() string {
			return fmt.Sprintf("%d 个账号", len(mgr.State.Accounts.Get()))
		}).Style(s.Of(
			s.FontSize(11),
			s.TextColor(colorBrand),
		))
	})

	ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(1), s.Background(colorGlassHairline)))

	// Account rows.
	ui.Column().Style(s.Of(s.Width(s.Fill), s.PaddingY(2), s.Gap(2))).Children(func() {
		ui.Dynamic(func() {
			accounts := mgr.State.Accounts.Get()
			for idx, acc := range accounts {
				accountPopoverRow(mgr, acc, idx+1, isSelected, popoverOpen)
			}
		})
	})

	ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(1), s.Background(colorGlassHairline)))

	// Bottom "添加账号…" action row.
	ui.ButtonBase().
		Label("添加账号").
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(42),
			s.Radius(10),
			s.PaddingX(10),
			s.Align(s.Center),
			s.Gap(10),
			s.Hover(s.Background(colorPopoverRowHover)),
		)).
		OnClick(func() {
			popoverOpen.Set(false)
			mgr.OpenAddAccountModal()
		}).
		Children(func() {
			ui.Icon(svgUserPlus).Style(s.Of(
				s.Size(18, 18),
				s.NoShrink(true),
				s.TextColor(colorUnreadPillBg),
			))
			ui.Text("添加账号…").Style(s.Of(
				s.Grow(1),
				s.FontSize(13),
				s.FontWeight(s.Medium),
			))
			ui.Text(addAccountShortcutLabel()).Style(s.Of(
				s.NoShrink(true),
				s.FontSize(12),
				s.TextColor(colorShortcutText),
			))
		})
}

func accountPopoverRow(
	mgr *app.AccountManager,
	acc domain.AccountProfile,
	index int,
	isSelected *ui.Selector[domain.AccountID],
	popoverOpen *ui.Signal[bool],
) {
	id := acc.ID

	ui.ButtonBase().
		Label(acc.DisplayName()).
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(52),
			s.Radius(10),
			s.PaddingX(10),
			s.Align(s.Center),
			s.Gap(10),
			s.Dynamic(func() s.Attr {
				if isSelected.Is(id) {
					return s.Background(colorPopoverSelected)
				}
				return s.Hover(s.Background(colorPopoverRowHover))
			}),
		)).
		OnClick(func() {
			popoverOpen.Set(false)
			mgr.SwitchAccount(id)
		}).
		ContextMenu(func(m *ui.Menu) {
			m.Item("切换到 " + acc.DisplayName()).OnClick(func() {
				popoverOpen.Set(false)
				mgr.SwitchAccount(id)
			})
			m.Separator()
			m.Item("退出并移除此账号").Danger().OnClick(func() {
				popoverOpen.Set(false)
				mgr.LogoutAccount(id)
			})
		}).
		Children(func() {
			// Circular account avatar (real Telegram profile photo when cached, initials fallback otherwise).
			accountAvatar(mgr, acc, 36, 13)

			// Name + phone.
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text(acc.DisplayName()).Style(s.Of(
					s.FontSize(13),
					s.FontWeight(s.Semibold),
					s.SingleLine(true),
					s.Ellipsis("…"),
				))
				ui.Text(accountSubtitle(acc)).Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true),
					s.Ellipsis("…"),
				))
			})

			// Right indicator: checkmark for active, unread pill if >0, else shortcut hint.
			ui.Show(func() bool {
				return isSelected.Is(id)
			}, func() {
				ui.Icon(svgCheckmark).Style(s.Of(
					s.Size(16, 16),
					s.NoShrink(true),
					s.TextColor(colorUnreadPillBg),
				))
			}, func() {
				if acc.LastUnread > 0 {
					unread := acc.LastUnread
					unreadPill(func() int { return unread })
				} else if index >= 1 && index <= 9 {
					ui.Text(accountShortcutLabel(index)).Style(s.Of(
						s.NoShrink(true),
						s.FontSize(12),
						s.TextColor(colorShortcutText),
					))
				}
			})
		})
}

// accountAvatar renders a logged-in account's circular Telegram profile photo when cached locally,
// falling back cleanly to colored initials when no photo is set or cached yet.
func accountAvatar(mgr *app.AccountManager, acc domain.AccountProfile, size float32, fontSize float32) {
	avatarBg := parseHexOrBrand(acc.AvatarColor)
	var bmp *ui.Bitmap
	if acc.AvatarLocalPath != "" {
		bmp, _ = mgr.LoadBitmap(acc.AvatarLocalPath, int(size*2))
	}
	ui.Box().Style(s.Of(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
		s.Radius(size/2),
		s.Overflow(s.Clip),
		s.Background(avatarBg),
		s.BorderColor(s.LightDark(s.RGBA(255, 255, 255, 0.75), s.RGBA(255, 255, 255, 0.14))),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
	)).Children(func() {
		if bmp != nil {
			ui.Image(bmp).
				Fit(ui.Cover).
				Label("账号头像 " + acc.DisplayName()).
				Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
		} else {
			ui.Text(acc.Initials()).Style(s.Of(
				s.TextColor(s.Hex("#FFFFFF")),
				s.FontSize(fontSize),
				s.FontWeight(s.Bold),
			))
		}
	})
}

func unreadPill(count func() int) {
	ui.Box().Style(s.Of(
		s.NoShrink(true),
		s.MinWidth(24),
		s.Height(20),
		s.PaddingX(7),
		s.Radius(10),
		s.Background(colorUnreadPillBg),
		s.Align(s.Center),
		s.Justify(s.Center),
	)).Children(func() {
		ui.Text(func() string {
			n := count()
			if n > 99 {
				return "99+"
			}
			return fmt.Sprintf("%d", n)
		}).Style(s.Of(
			s.TextColor(s.Hex("#FFFFFF")),
			s.FontSize(11),
			s.FontWeight(s.Bold),
		))
	})
}

func formatAccountPhone(phone string) string {
	return domain.FormatPhoneNumber(phone)
}

func accountSubtitle(acc domain.AccountProfile) string {
	if phone := formatAccountPhone(acc.Phone); phone != "" {
		return phone
	}
	return connectionLabel(acc.Connection)
}

func accountShortcutLabel(index int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("⌘%d", index)
	}
	return fmt.Sprintf("Ctrl+%d", index)
}

func addAccountShortcutLabel() string {
	if runtime.GOOS == "darwin" {
		return "⇧⌘A"
	}
	return "Ctrl+Shift+A"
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
