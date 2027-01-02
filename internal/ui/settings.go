package tgview

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// queryTGURLScheme checks OS tg:// URL scheme registration (overridden in headless UI tests where
// mygo.App.Run() is not running, avoiding onMain deadlock).
var queryTGURLScheme = func() bool {
	return mygo.App.IsURLSchemeRegistered("tg")
}

// settingsDialog configures Telegram API credentials, proxy settings, tg:// URL scheme, cache, tray close behavior, and logged-in accounts.
func settingsDialog(mgr *app.AccountManager) {
	hasStatus := ui.NewMemo(func() bool {
		return mgr.State.SettingsMessage.Get() != ""
	})
	ui.Watch(mgr.State.CloseToTray.Get, func(enabled, _ bool) {
		mgr.PersistCloseToTray(enabled)
	})
	ui.Watch(mgr.State.NotificationsEnabled.Get, func(enabled, _ bool) {
		mgr.PersistNotificationsEnabled(enabled)
	})
	ui.Watch(mgr.State.NotificationPreview.Get, func(enabled, _ bool) {
		mgr.PersistNotificationPreview(enabled)
	})
	ui.Watch(mgr.State.NotificationSound.Get, func(enabled, _ bool) {
		mgr.PersistNotificationSound(enabled)
	})
	ui.Watch(mgr.State.NotificationBadge.Get, func(enabled, _ bool) {
		mgr.PersistNotificationBadge(enabled)
	})
	themeIdx := ui.NewSignal(domain.ThemeModeIndex(mgr.State.ThemeMode.Peek()))
	ui.Watch(themeIdx.Get, func(idx, _ int) {
		next := domain.ThemeModeFromIndex(idx)
		if mgr.State.ThemeMode.Peek() != next {
			mgr.PersistThemeMode(next)
			mgr.State.ThemeMode.Set(next)
		}
	})
	ui.Watch(mgr.State.ThemeMode.Get, func(mode, _ domain.ThemeMode) {
		idx := domain.ThemeModeIndex(mode)
		if themeIdx.Peek() != idx {
			themeIdx.Set(idx)
		}
	})

	ui.Dialog(mgr.State.ShowSettings, func(panel ui.Element) {
		tgSchemeRegistered := ui.NewSignal(queryTGURLScheme())
		activeTab := ui.NewSignal(0)
		mgr.RefreshCacheStats()

		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(504),
				s.MaxHeight(640),
				s.Overflow(s.Scroll),
				s.Padding(22),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(14),
			))

		// Dialog header: title and subtle circular X close icon button.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(12))).Children(func() {
			ui.Text("TelegramGO 设置").Style(s.Of(s.FontSize(17), s.FontWeight(s.Bold), s.Grow(1)))
			ui.ButtonBase().
				Label("关闭设置").
				Tooltip("关闭").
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
					mgr.State.ShowSettings.Set(false)
				}).
				Children(func() {
					ui.Icon(svgWindowClose).Style(s.Size(12, 12))
				})
		})

		// Top-level segmented pagination separating general settings, notifications, and multi-account management.
		ui.Segmented(activeTab, "常规设置", "消息通知", "已登录账号").
			FillEqually().
			Label("设置分页")

		ui.DynamicOn(activeTab.Get, func(tab int) {
			switch tab {
			case 1:
				renderSettingsNotificationsTab(mgr)
			case 2:
				renderSettingsAccountsTab(mgr)
			default:
				renderSettingsGeneralTab(mgr, hasStatus, tgSchemeRegistered, themeIdx)
			}
		})
	})
}

func renderSettingsGeneralTab(mgr *app.AccountManager, hasStatus *ui.Memo[bool], tgSchemeRegistered *ui.Signal[bool], themeIdx *ui.Signal[int]) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
		// Appearance theme mode selector: Auto (follow OS), Light, or Dark.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(12))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("外观主题").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("自动跟随系统外观，或手动切换为浅色 / 深色模式").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Segmented(themeIdx, "自动", "浅色", "深色").
				FillEqually().
				Label("外观主题选择").
				Style(s.Of(s.Width(180), s.NoShrink(true)))
		})

		ui.Divider()

		// Telegram API credentials section.
		ui.Text("Telegram API 凭证（从 my.telegram.org 获取）").Style(s.Of(
			s.FontSize(13),
			s.FontWeight(s.Semibold),
		))
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.TextInput(mgr.State.APIIDInput).
				Placeholder("API ID (数字)").
				Label("API ID").
				Style(s.Width(140))
			ui.TextInput(mgr.State.APIHashInput).
				Placeholder("API Hash").
				Label("API Hash").
				Style(s.Grow(1))
		})

		// Network proxy section.
		ui.Text("网络代理设置（SOCKS5 / HTTP / 直连）").Style(s.Of(
			s.FontSize(13),
			s.FontWeight(s.Semibold),
		))
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.Select(mgr.State.ProxyTypeInput, []string{
				string(domain.ProxyNone),
				string(domain.ProxySOCKS5),
				string(domain.ProxyHTTP),
			}).Style(s.Width(110))
			ui.TextInput(mgr.State.ProxyHostInput).
				Placeholder("代理主机 (如 127.0.0.1)").
				Label("代理主机").
				Style(s.Grow(1))
			ui.TextInput(mgr.State.ProxyPortInput).
				Placeholder("端口").
				Label("代理端口").
				Style(s.Width(80))
		})
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.TextInput(mgr.State.ProxyUserInput).
				Placeholder("用户名（可选）").
				Label("代理用户名").
				Style(s.Grow(1))
			ui.TextInput(mgr.State.ProxyPassInput).
				Password(true).
				Placeholder("密码（可选）").
				Label("代理密码").
				Style(s.Grow(1))
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Show(hasStatus, func() {
				ui.Text(mgr.State.SettingsMessage).Style(s.Of(
					s.FontSize(12),
					s.TextColor(colorBrand),
					s.Grow(1),
				))
			})
			ui.Spacer()
			ui.PrimaryButton("保存配置").OnClick(func() {
				mgr.SaveSettings()
			})
		})

		ui.Divider()

		// Window close behavior: default minimize to system tray toggle.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Text("点击关闭按钮默认最小化到托盘").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("开启后点击右上角关闭按钮直接隐藏到系统托盘，不再弹出确认框").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Switch(mgr.State.CloseToTray, "").Label("关闭按钮默认最小化到托盘")
		})

		ui.Divider()

		// System tg:// deep-link protocol handler registration.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Text("系统 tg:// 短链协议关联").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text(func() string {
					if tgSchemeRegistered.Get() {
						return "已注册：浏览器点击 tg:// 链接时直接唤起 TelegramGO"
					}
					return "未注册：点击右侧按钮可将 TelegramGO 设为系统 tg:// 处理程序"
				}).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
			})
			ui.Button(func() string {
				if tgSchemeRegistered.Get() {
					return "取消关联"
				}
				return "注册 tg://"
			}).Label("切换 tg 协议关联").OnClick(func() {
				if tgSchemeRegistered.Peek() {
					if err := mygo.App.UnregisterURLScheme("tg"); err != nil {
						mgr.State.SettingsMessage.Set("取消 tg:// 协议关联失败：" + err.Error())
					} else {
						tgSchemeRegistered.Set(false)
						mgr.State.SettingsMessage.Set("已取消系统 tg:// 协议关联")
					}
					return
				}
				if err := mygo.App.RegisterURLScheme("tg"); err != nil {
					mgr.State.SettingsMessage.Set("注册 tg:// 协议失败：" + err.Error())
				} else {
					tgSchemeRegistered.Set(true)
					mgr.State.SettingsMessage.Set("已注册系统 tg:// 短链协议")
				}
			})
		})

		ui.Divider()

		// Local account data directory, media cache usage, and one-click open/clear actions.
		dataDir := mgr.DataDir()
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("存储与缓存").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text(mgr.State.CacheStatsText).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Text)))
				if dataDir != "" {
					ui.Text("账号数据目录：" + dataDir).
						Tooltip(dataDir).
						Style(s.Of(
							s.FontSize(11),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
							s.Ellipsis("…"),
						))
				}
				ui.Text("账号登录状态保存在软件当前目录的 account_data 文件夹，清除缓存不会退出账号").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Column().Style(s.Of(s.NoShrink(true), s.Align(s.End), s.Gap(6))).Children(func() {
				if dataDir != "" {
					ui.Button("打开目录").
						Label("打开账号数据目录").
						OnClick(func() {
							if err := mygo.Shell.OpenPath(dataDir); err != nil {
								mgr.State.SettingsMessage.Set("打开账号数据目录失败：" + err.Error())
							}
						})
				}
				ui.Button(func() string {
					if mgr.State.ClearingCache.Get() {
						return "清理中…"
					}
					return "清除缓存"
				}).
					Label("清除本地缓存").
					Disabled(mgr.State.ClearingCache).
					OnClick(func() {
						mgr.ClearCache()
					})
			})
		})
	})
}

func renderSettingsNotificationsTab(mgr *app.AccountManager) {
	notificationsOff := func() bool {
		return !mgr.State.NotificationsEnabled.Get()
	}
	hasNotifStatus := func() bool {
		return mgr.State.NotificationStatus.Get() != ""
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.MinHeight(340), s.Gap(12))).Children(func() {
		// Master OS desktop notification toggle.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("启用系统消息通知").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("收到新消息时通过操作系统原生通知横幅提醒，点击横幅可直接跳转到对应会话").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Switch(mgr.State.NotificationsEnabled, "").Label("启用系统消息通知")
		})

		ui.Divider()

		// Privacy preview toggle.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("显示消息内容预览").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("关闭后系统通知仅提示“收到一条新消息”，保护桌面隐私").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Switch(mgr.State.NotificationPreview, "").
				Label("显示消息内容预览").
				Disabled(notificationsOff)
		})

		// Sound toggle.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("通知提示音").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("弹出系统通知时播放系统提示音（静音消息与已静音会话自动静音）").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Switch(mgr.State.NotificationSound, "").
				Label("通知提示音").
				Disabled(notificationsOff)
		})

		ui.Divider()

		// Taskbar / Dock unread badge count toggle.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("任务栏 / 程序坞未读角标").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("在系统任务栏或 Dock 图标上实时显示未静音会话的未读消息数").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Switch(mgr.State.NotificationBadge, "").Label("显示未读角标")
		})

		ui.Divider()

		// Test notification trigger & smart suppression note.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Text("测试系统通知").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text("已静音、已归档或当前正位于前台查看的会话不会重复弹窗提醒").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.Button("发送测试通知").
				Label("发送测试通知").
				OnClick(func() {
					mgr.SendTestNotification()
				})
		})

		ui.Show(hasNotifStatus, func() {
			ui.Text(mgr.State.NotificationStatus).Style(s.Of(
				s.FontSize(12),
				s.TextColor(colorBrand),
			))
		})
	})
}

func renderSettingsAccountsTab(mgr *app.AccountManager) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.MinHeight(340), s.Gap(12))).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Text("多账号管理").Style(s.Of(s.FontSize(14), s.FontWeight(s.Semibold)))
				ui.Text("仅当前活跃账号保持长连接，其余账号自动休眠省电").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			ui.PrimaryButton("+ 添加账号").OnClick(func() {
				mgr.State.ShowSettings.Set(false)
				mgr.OpenAddAccountModal()
			})
		})

		ui.Divider()

		ui.Show(func() bool {
			return len(mgr.State.Accounts.Get()) == 0
		}, func() {
			ui.Box().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(28, 16),
				s.Radius(12),
				s.Background(s.Palette.SurfaceHover),
				s.Align(s.Center),
				s.Justify(s.Center),
			)).Children(func() {
				ui.Text("尚未登录任何账号，点击右上角“+ 添加账号”登录").Style(s.Of(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
				))
			})
		})

		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.Dynamic(func() {
				for _, acc := range mgr.State.Accounts.Get() {
					acc := acc
					id := acc.ID
					isActive := func() bool {
						return mgr.State.ActiveAccountID.Get() == id
					}
					sub := accountSubtitle(acc)
					conn := connectionLabel(acc.Connection)
					detail := conn
					if sub != "" && sub != conn {
						detail = sub + " · " + conn
					}

					ui.Row().Style(s.Of(
						s.Width(s.Fill),
						s.Padding(10, 12),
						s.Radius(12),
						s.Background(s.Palette.SurfaceHover),
						s.BorderColor(colorCodeBorder),
						s.BorderWidth(1),
						s.Align(s.Center),
						s.Gap(10),
					)).Children(func() {
						// Circular account avatar matching the bottom switcher dock and popover list.
						accountAvatar(mgr, acc, 34, 12)

						ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
							ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
								ui.Text(acc.DisplayName()).Style(s.Of(
									s.FontSize(13),
									s.FontWeight(s.Semibold),
									s.SingleLine(true),
									s.Ellipsis("…"),
								))
								ui.Show(isActive, func() {
									ui.Text("当前").Style(s.Of(
										s.FontSize(10),
										s.FontWeight(s.Semibold),
										s.TextColor(colorBrand),
										s.Padding(2, 6),
										s.Radius(6),
										s.Background(colorInlinePrimaryBg),
										s.NoShrink(true),
									))
								})
							})
							ui.Text(detail).Style(s.Of(
								s.FontSize(11),
								s.TextColor(s.Palette.TextMuted),
								s.SingleLine(true),
								s.Ellipsis("…"),
							))
						})

						ui.Button("切换").
							Label("切换账号 " + acc.DisplayName()).
							Disabled(isActive).
							OnClick(func() {
								mgr.SwitchAccount(id)
								mgr.State.ShowSettings.Set(false)
							})
						ui.Button("退出").
							Label("退出账号 " + acc.DisplayName()).
							OnClick(func() {
								mgr.LogoutAccount(id)
							})
					})
				}
			})
		})
	})
}
