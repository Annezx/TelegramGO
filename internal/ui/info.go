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
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingY(8))).Children(func() {
					ui.Box().Style(s.Of(
						s.Size(64, 64),
						s.Radius(32),
						s.Background(parseHexOrBrand(d.AvatarColor)),
						s.Align(s.Center),
						s.Justify(s.Center),
					)).Children(func() {
						ui.Text(d.Initials()).Style(s.Of(
							s.TextColor(s.Hex("#FFFFFF")),
							s.FontSize(22),
							s.FontWeight(s.Bold),
						))
					})
					ui.Text(d.Title).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
					if d.Username != "" {
						ui.Text("@" + d.Username).Style(s.Of(s.FontSize(13), s.TextColor(colorBrand)))
					}
				})

				ui.Divider()

				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
					infoKV("会话标识", d.Peer.String())
					infoKV("类型", string(d.Peer.Type))
					if d.MemberCount > 0 {
						infoKV("成员/订阅数", fmt.Sprintf("%d", d.MemberCount))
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
