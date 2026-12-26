package tgview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// authCard renders the phone / OTP / 2FA / QR login workflow.
// When modal is true, a cancel button closes the dialog without disrupting the active account.
func authCard(mgr *app.AccountManager, modal bool) {
	hasErr := ui.NewMemo(func() bool {
		return mgr.State.AuthError.Get() != ""
	})

	ui.Column().
		Material(glassMatPopover).
		Style(s.Of(
			s.Width(408),
			s.Radius(20),
			s.BorderColor(colorPopoverBorder),
			s.BorderWidth(1),
			shadowFloatingPanel,
			s.Padding(24),
			s.Gap(14),
		)).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				title := "登录 TelegramGO"
				if modal {
					title = "添加新账号"
				}
				ui.Text(title).Style(s.Of(s.FontSize(18), s.FontWeight(s.Bold)))
				ui.Text("多账号独立隔离 · 仅活跃账号保活").Style(s.Of(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
				))
			})
			if modal {
				ui.Button("取消").OnClick(func() {
					mgr.CancelPendingAuth()
				})
			}
		})

		ui.Divider()

		ui.DynamicOn(mgr.State.AuthStep.Get, func(step domain.AuthStep) {
			switch step {
			case domain.AuthStepCode:
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
					ui.Textf("验证码已发送至 %s", mgr.State.AuthPhone).Style(s.Of(
						s.FontSize(13),
						s.TextColor(s.Palette.TextMuted),
					))
					ui.Text(func() string {
						if h := mgr.State.AuthCodeHint.Get(); h != "" {
							return h
						}
						return "请输入收到的验证码"
					}).Style(s.Of(
						s.FontSize(12),
						s.TextColor(colorBrand),
					))
					ui.DynamicOn(mgr.State.AuthCodeLength.Get, func(codeLen int) {
						if codeLen <= 0 {
							codeLen = 6
						}
						ui.OneTimeCodeInput(mgr.State.AuthCode).
							Length(codeLen).
							OnComplete(func(code string) {
								mgr.SubmitAuthCode(code)
							}).
							OnSubmit(func() {
								mgr.SubmitAuthCode(mgr.State.AuthCode.Peek())
							}).
							Label("验证码")
					})
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
						ui.Button("返回修改手机号").OnClick(func() {
							mgr.State.AuthError.Set("")
							mgr.State.AuthStep.Set(domain.AuthStepPhone)
						})
						ui.Button(func() string {
							if mgr.State.AuthCodeLength.Get() == 5 {
								return "改用 6 位"
							}
							return "改用 5 位"
						}).OnClick(func() {
							mgr.State.AuthCode.Set("")
							if mgr.State.AuthCodeLength.Peek() == 5 {
								mgr.State.AuthCodeLength.Set(6)
							} else {
								mgr.State.AuthCodeLength.Set(5)
							}
						})
						ui.Spacer()
						ui.PrimaryButton("验证登录").
							Disabled(mgr.State.AuthLoading).
							OnClick(func() {
								mgr.SubmitAuthCode(mgr.State.AuthCode.Peek())
							})
					})
				})

			case domain.AuthStepPassword:
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
					ui.Text("该账号已开启两步验证（2FA），请输入云密码：").Style(s.Of(
						s.FontSize(13),
						s.TextColor(s.Palette.TextMuted),
					))
					ui.Text(func() string {
						if h := mgr.State.AuthPasswordHint.Get(); h != "" {
							return "提示：" + h
						}
						return ""
					}).Style(s.Of(s.FontSize(12), s.TextColor(colorBrand)))

					ui.TextInput(mgr.State.AuthPassword).
						Password(true).
						Placeholder("输入两步验证密码").
						OnSubmit(func() {
							mgr.SubmitAuthPassword()
						}).
						Label("两步验证密码").
						Style(s.Width(s.Fill))

					ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.End), s.Gap(8))).Children(func() {
						ui.PrimaryButton("确认密码").
							Disabled(mgr.State.AuthLoading).
							OnClick(func() {
								mgr.SubmitAuthPassword()
							})
					})
				})

			case domain.AuthStepQR:
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
					ui.Text("使用手机 Telegram → 设置 → 设备 → 关联桌面设备 扫码登录").Style(s.Of(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
					))
					ui.Box().Style(s.Of(
						s.Width(s.Fill),
						s.Padding(16),
						s.Radius(12),
						s.Background(s.Palette.SurfaceHover),
						s.Align(s.Center),
						s.Justify(s.Center),
					)).Children(func() {
						ui.Text(func() string {
							u := mgr.State.AuthQRURL.Get()
							if u == "" {
								return "正在生成二维码令牌…"
							}
							return u
						}).Style(s.Of(s.FontSize(11), s.TextColor(colorBrand)))
					})
					ui.Button("改用手机号登录").OnClick(func() {
						mgr.State.AuthError.Set("")
						mgr.State.AuthStep.Set(domain.AuthStepPhone)
					})
				})

			default: // AuthStepPhone
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
					ui.Text("国际手机号").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
					ui.TextInput(mgr.State.AuthPhone).
						Placeholder("+86 138 0013 8000").
						OnSubmit(func() {
							mgr.SubmitPhone()
						}).
						Label("手机号").
						Style(s.Width(s.Fill))

					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
						ui.Button("扫码登录 (QR)").
							Disabled(mgr.State.AuthLoading).
							OnClick(func() {
								mgr.StartQRAuth()
							})
						ui.Spacer()
						ui.PrimaryButton("获取验证码").
							Disabled(mgr.State.AuthLoading).
							OnClick(func() {
								mgr.SubmitPhone()
							})
					})
				})
			}
		})

		ui.Show(hasErr, func() {
			ui.Box().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Radius(8),
				s.Background(colorDangerBg),
			)).Children(func() {
				ui.Text(mgr.State.AuthError).Style(s.Of(
					s.FontSize(12),
					s.TextColor(s.Palette.Danger),
				))
			})
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center))).Children(func() {
			ui.Button("代理与 API 设置").OnClick(func() {
				mgr.State.ShowSettings.Set(true)
			})
			ui.Show(mgr.State.AuthLoading, func() {
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Spinner()
					ui.Text("处理中…").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})
			})
		})
	})
}

func addAccountDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.ShowAddAccount, func(panel ui.Element) {
		panel.Style(s.Padding(0), s.Background(s.Transparent))
		authCard(mgr, true)
	})
}
