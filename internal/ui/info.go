package tgview

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// infoDrawer shows details about the currently selected chat or channel on the right side.
func infoDrawer(mgr *app.AccountManager) {
	activeDialog := ui.NewMemo(func() *domain.Dialog {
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
	})

	ui.Show(mgr.State.ShowInfoDrawer, func() {
		c := ui.Current()
		ui.Column().Style(styleInfoDrawer).Children(func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
				ui.Text("会话详情").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1)))
				ui.Button("×").Label("关闭详情").OnClick(func() {
					mgr.State.ShowInfoDrawer.Set(false)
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

				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingY(8))).Children(func() {
					peerAvatar(mgr, *d, 64, 22, false)
					ui.Text(d.Title).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
					if d.Username != "" {
						ui.Text("@" + d.Username).Style(s.Of(s.FontSize(13), s.TextColor(colorBrand)))
					}
					if bi != nil && bi.Description != "" {
						ui.Text(bi.Description).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
					}
				})

				ui.Divider()

				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
					infoKV("会话标识", d.Peer.String())
					kind := string(d.Peer.Type)
					if d.IsBot {
						kind = "机器人 (Bot)"
					}
					infoKV("类型", kind)
					if d.MemberCount > 0 {
						infoKV("成员/订阅数", fmt.Sprintf("%d", d.MemberCount))
					}
					if d.Username != "" {
						shortLink := "https://t.me/" + d.Username
						infoKV("短链", "t.me/"+d.Username)
						ui.Button("复制 t.me 短链").
							Label("复制会话短链").
							Style(s.Width(s.Fill)).
							OnClick(func() {
								c.WriteClipboard(shortLink)
								c.Toast("已复制短链：" + shortLink)
							})
					}
					if d.IsBot {
						ui.PrimaryButton("重启机器人 (/start)").
							Label("重启当前机器人").
							Style(s.Width(s.Fill)).
							OnClick(func() {
								mgr.StartActiveBot("")
							})
					}
					infoKV("保活策略", "仅活跃账号保活")
				})
			})
		})
	})
}

func infoKV(label, val string) {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.SpaceBetween))).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		ui.Text(val).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium)))
	})
}
