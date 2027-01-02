package tgview

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// infoDrawer renders a macOS Telegram-style frosted glass inspector sheet on the right side.
func infoDrawer(mgr *app.AccountManager) {
	activeDialog := ui.NewMemoFunc(func() *domain.Dialog {
		peer := mgr.State.ActivePeer.Get()
		if peer.IsZero() {
			return nil
		}
		for _, d := range mgr.State.Dialogs.Get() {
			if d.Peer == peer {
				cp := d
				return &cp
			}
		}
		return nil
	}, dialogPtrEqual)

	ui.Show(mgr.State.ShowInfoDrawer, func() {
		c := ui.Current()
		drawer := ui.Column().Style(styleInfoDrawer)
		applyFrostedSurface(drawer, glassBlurSidebar, colorInfoDrawerBg, 0, false).Children(func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
				ui.Text("会话详情").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1)))
				ui.ButtonBase().
					Label("关闭详情").
					Style(s.Of(
						s.Size(28, 28),
						s.Radius(14),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(s.Palette.TextMuted),
						s.Hover(s.Background(colorHeaderBtnHover)),
					)).
					OnClick(func() {
						mgr.State.ShowInfoDrawer.Set(false)
					}).
					Children(func() {
						ui.Text("×").Style(s.FontSize(15))
					})
			})

			ui.Divider()

			ui.Dynamic(func() {
				d := activeDialog.Get()
				if d == nil {
					ui.Text("未选择会话").Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				bi := mgr.State.ActiveBotInfo.Get()

				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingY(10))).Children(func() {
					peerAvatar(mgr, *d, 72, 24, false)
					ui.Text(d.Title).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
					if d.Username != "" {
						ui.Text("@" + d.Username).Style(s.Of(s.FontSize(13), s.TextColor(colorBrand)))
					}
					if bi != nil && bi.Description != "" {
						ui.Text(bi.Description).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
					}
				})

				// Apple Settings-style grouped translucent metadata card.
				ui.Column().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(12),
					s.Radius(12),
					s.Background(colorGroupedCardBg),
					s.BorderColor(colorGroupedCardBorder),
					s.BorderWidth(1),
					s.Gap(8),
				)).Children(func() {
					infoKV("会话标识", d.Peer.String())
					kind := "私聊"
					switch d.Peer.Type {
					case domain.PeerChat:
						kind = "群组"
					case domain.PeerChannel:
						if d.IsGroup() {
							kind = "超级群组"
						} else {
							kind = "频道"
						}
					default:
						if d.IsBot {
							kind = "机器人 (Bot)"
						}
					}
					infoKV("类型", kind)
					if d.MemberCount > 0 {
						memberLabel := "成员数"
						if d.IsChannel() {
							memberLabel = "订阅者"
						}
						infoKV(memberLabel, fmt.Sprintf("%d", d.MemberCount))
					}
					if d.NotJoined {
						status := "未加入"
						if d.JoinRequestSent {
							status = "等待入群审批"
						}
						infoKV("成员状态", status)
					}
					if d.Username != "" {
						infoKV("短链", "t.me/"+d.Username)
					}
					infoKV("保活策略", "仅活跃账号保活")
				})

				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
					if d.CanJoin() {
						dlgSnap := *d
						ui.PrimaryButton(func() string {
							if mgr.State.JoiningPeer.Get() {
								return "正在加入…"
							}
							return dlgSnap.JoinActionLabel()
						}).
							Label("详情页加入群组").
							Style(s.Of(s.Width(s.Fill), s.Radius(10))).
							Disabled(func() bool {
								return mgr.State.JoiningPeer.Get() || dlgSnap.JoinRequestSent
							}).
							OnClick(func() {
								mgr.JoinActivePeer()
							})
					}
					if d.Username != "" {
						shortLink := "https://t.me/" + d.Username
						ui.Button("复制 t.me 短链").
							Label("复制会话短链").
							Style(s.Of(s.Width(s.Fill), s.Radius(10))).
							OnClick(func() {
								c.WriteClipboard(shortLink)
								c.Toast("已复制短链：" + shortLink)
							})
					}
					if d.IsBot {
						ui.PrimaryButton("重启机器人 (/start)").
							Label("重启当前机器人").
							Style(s.Of(s.Width(s.Fill), s.Radius(10))).
							OnClick(func() {
								mgr.StartActiveBot("")
							})
					}
				})
			})
		})
	})
}

func infoKV(label, val string) {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center))).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		ui.Text(val).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium)))
	})
}
