package tgview

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgQRTelegramPlane = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M20.665 3.717l-17.73 6.837c-1.21.486-1.203 1.161-.222 1.462l4.552 1.42 10.532-6.645c.498-.303.953-.14.579.192l-8.533 7.701-.314 4.692c.46 0 .663-.211.921-.46l2.211-2.15 4.599 3.397c.848.467 1.457.227 1.668-.785l3.019-14.228c.309-1.239-.473-1.8-1.282-1.434z"/></svg>`))
	qrModuleDarkColor  = s.Hex("#0B1220")
	qrCardWhiteBg      = s.Hex("#FFFFFF")
	qrCardBorderColor  = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.16))
	qrEmblemBlue       = s.Hex("#2AABEE")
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
							mgr.SwitchAuthToPhone()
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
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(12))).Children(func() {
					// Crisp pure-white QR card (high contrast in both Light and Dark modes for instant scanning).
					ui.Box().
						Label("登录二维码卡片").
						Style(s.Of(
							s.Size(228, 228),
							s.Radius(18),
							s.Padding(6),
							s.Background(qrCardWhiteBg),
							s.BorderColor(qrCardBorderColor),
							s.BorderWidth(1),
							shadowGlassControl,
							s.Align(s.Center),
							s.Justify(s.Center),
						)).
						Children(func() {
							ui.DynamicOn(mgr.State.AuthQRURL.Get, func(qrURL string) {
								if qrURL == "" {
									ui.Column().Style(s.Of(s.Align(s.Center), s.Justify(s.Center), s.Gap(10))).Children(func() {
										ui.Spinner()
										ui.Text("正在连接并生成二维码…").Style(s.Of(
											s.FontSize(12),
											s.TextColor(s.Hex("#64748B")),
										))
									})
									return
								}

								qr, err := qrcode.New(qrURL, qrcode.High)
								if err != nil {
									ui.Text("二维码生成失败，请点击刷新重试").Style(s.Of(
										s.FontSize(12),
										s.TextColor(s.Palette.Danger),
									))
									return
								}
								matrix := qr.Bitmap()

								ui.Box().
									Label("登录二维码").
									Style(s.Of(
										s.Width(s.Fill),
										s.Height(s.Fill),
										s.Align(s.Center),
										s.Justify(s.Center),
									)).
									Draw(func(p *ui.Painter, r ui.Rect) {
										n := len(matrix)
										if n == 0 || r.W <= 0 || r.H <= 0 {
											return
										}
										side := min(r.W, r.H)
										ox := r.X + (r.W-side)/2
										oy := r.Y + (r.H-side)/2
										p.Fill(r, qrCardWhiteBg, 12)
										for row := 0; row < n; row++ {
											y0 := oy + float32(math.Floor(float64(row)*float64(side)/float64(n)))
											y1 := oy + float32(math.Floor(float64(row+1)*float64(side)/float64(n)))
											mh := max(float32(1), y1-y0)
											cols := matrix[row]
											for col := 0; col < len(cols); col++ {
												if !cols[col] {
													continue
												}
												x0 := ox + float32(math.Floor(float64(col)*float64(side)/float64(n)))
												x1 := ox + float32(math.Floor(float64(col+1)*float64(side)/float64(n)))
												mw := max(float32(1), x1-x0)
												p.Fill(ui.Rect{X: x0, Y: y0, W: mw, H: mh}, qrModuleDarkColor, 0)
											}
										}
									}).
									Children(func() {
										// Centered circular Telegram emblem (safe within 30% High ECC budget).
										ui.Box().Style(s.Of(
											s.Size(42, 42),
											s.Radius(21),
											s.Background(qrCardWhiteBg),
											s.Align(s.Center),
											s.Justify(s.Center),
										)).Children(func() {
											ui.Box().Style(s.Of(
												s.Size(34, 34),
												s.Radius(17),
												s.Background(qrEmblemBlue),
												s.Align(s.Center),
												s.Justify(s.Center),
											)).Children(func() {
												ui.Icon(svgQRTelegramPlane).Style(s.Of(
													s.Size(18, 18),
													s.TextColor(qrCardWhiteBg),
												))
											})
										})
									})
							})
						})

					ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(3))).Children(func() {
						ui.Text("使用手机 Telegram 扫码登录").Style(s.Of(
							s.FontSize(13),
							s.FontWeight(s.Semibold),
						))
						ui.Text("打开手机端 设置 → 设备 → 关联桌面设备").Style(s.Of(
							s.FontSize(12),
							s.TextColor(s.Palette.TextMuted),
						))
					})

					ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.Center), s.Gap(8))).Children(func() {
						ui.Button("刷新二维码").
							Disabled(mgr.State.AuthLoading).
							OnClick(func() {
								mgr.StartQRAuth()
							})
						ui.Button("改用手机号登录").OnClick(func() {
							mgr.SwitchAuthToPhone()
						})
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
