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

// settingsDialog configures Telegram API credentials, proxy settings, tg:// URL scheme, cache, and logged-in accounts.
func settingsDialog(mgr *app.AccountManager) {
	hasStatus := ui.NewMemo(func() bool {
		return mgr.State.SettingsMessage.Get() != ""
	})

	ui.Dialog(mgr.State.ShowSettings, func(panel ui.Element) {
		tgSchemeRegistered := ui.NewSignal(queryTGURLScheme())
		mgr.RefreshCacheStats()

		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(492),
				s.MaxHeight(640),
				s.Overflow(s.Scroll),
				s.Padding(22),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(12),
			))

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
			ui.Text("TelegramGO 设置").Style(s.Of(s.FontSize(17), s.FontWeight(s.Bold), s.Grow(1)))
			ui.Switch(mgr.State.DarkMode, "深色模式")
			ui.Button("关闭").OnClick(func() {
				mgr.State.ShowSettings.Set(false)
			})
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

		// Local media cache usage and one-click clear cache.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Text("存储与缓存").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
				ui.Text(mgr.State.CacheStatsText).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Text)))
				ui.Text("清除图片、视频流缓冲与缩略图缓存，不会退出账号或删除“下载”文件夹中的文件").Style(s.Of(
					s.FontSize(11),
					s.TextColor(s.Palette.TextMuted),
				))
			})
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

		ui.Divider()

		// Multi-account overview.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
			ui.Text("已登录账号（策略：仅活跃账号保活）").Style(s.Of(
				s.FontSize(13),
				s.FontWeight(s.Semibold),
				s.Grow(1),
			))
			ui.Button("+ 添加账号").OnClick(func() {
				mgr.State.ShowSettings.Set(false)
				mgr.OpenAddAccountModal()
			})
		})

		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
			ui.For(mgr.State.Accounts, func(a domain.AccountProfile) domain.AccountID {
				return a.ID
			}, func(acc domain.AccountProfile) {
				id := acc.ID
				ui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Radius(8),
					s.Background(s.Palette.SurfaceHover),
					s.Align(s.Center),
					s.Gap(8),
				)).Children(func() {
					ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
						ui.Text(acc.DisplayName()).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
						ui.Text(connectionLabel(acc.Connection)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
					})
					ui.Button("切换").OnClick(func() {
						mgr.SwitchAccount(id)
						mgr.State.ShowSettings.Set(false)
					})
					ui.Button("退出").OnClick(func() {
						mgr.LogoutAccount(id)
					})
				})
			})
		})
	})
}
