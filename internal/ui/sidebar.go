package tgview

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// dialogSidebar renders the active account header, search field, folder tabs, and virtualized dialog list.
func dialogSidebar(mgr *app.AccountManager) {
	filtered := ui.NewMemoFunc(func() []domain.Dialog {
		all := mgr.State.Dialogs.Get()
		query := strings.ToLower(strings.TrimSpace(mgr.State.SearchQuery.Get()))
		folder := app.FolderFromIndex(mgr.State.FolderIndex.Get())

		out := make([]domain.Dialog, 0, len(all))
		for _, d := range all {
			if !d.MatchesFolder(folder) {
				continue
			}
			if query != "" {
				haystack := strings.ToLower(d.Title + " " + d.Username + " " + d.LastMessageText)
				if !strings.Contains(haystack, query) {
					continue
				}
			}
			out = append(out, d)
		}
		return out
	}, nil)

	activeAccountName := ui.NewMemo(func() string {
		id := mgr.State.ActiveAccountID.Get()
		for _, a := range mgr.State.Accounts.Get() {
			if a.ID == id {
				return a.DisplayName()
			}
		}
		return "TelegramGO"
	})

	ui.Column().Style(styleSidebar).Children(func() {
		// Active account top header (draggable window handle).
		ui.Row().Style(styleHeaderBar).DragWindow().Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Text(activeAccountName).Style(s.Of(
						s.FontSize(15),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
					))
					if mgr.IsMockMode() {
						ui.Badge("演示").Style(s.FontSize(10))
					}
				})
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(5))).Children(func() {
					ui.Box().Style(s.Of(
						s.Size(7, 7),
						s.Radius(4),
						s.Dynamic(func() s.Attr {
							return s.Background(connectionDotColor(mgr.State.Connection.Get()))
						}),
					))
					ui.Text(func() string {
						return connectionLabel(mgr.State.Connection.Get())
					}).Style(s.Of(
						s.FontSize(11),
						s.TextColor(s.Palette.TextMuted),
					))
				})
			})
		})

		// Search box & folder segmented tabs.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Gap(8),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 1, 0)),
		)).Children(func() {
			ui.SearchField(mgr.State.SearchQuery).
				Placeholder("搜索会话、用户名或消息…").
				Label("搜索会话").
				Style(s.Width(s.Fill))

			ui.Segmented(mgr.State.FolderIndex, "全部", "私聊", "群组", "频道", "未读").
				Style(s.Width(s.Fill))
		})

		// Virtualized dialog list.
		ui.List(filtered, func(d domain.Dialog) domain.PeerKey {
			return d.Peer
		}, func(d domain.Dialog, r ui.ListRow) {
			dialogRow(mgr, d, r)
		}).
			Select(mgr.State.ActivePeer).
			RowHeight(68).
			Label("会话列表").
			RowLabel(func(d domain.Dialog) string { return d.Title }).
			Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)))

		// Bottom account switcher bar (with upward Popover & Settings button).
		accountBottomBar(mgr)
	})
}

func dialogRow(mgr *app.AccountManager, d domain.Dialog, r ui.ListRow) {
	avatarColor := parseHexOrBrand(d.AvatarColor)
	preview := d.LastMessageText
	if d.Draft != "" {
		preview = "[草稿] " + d.Draft
	} else if d.LastMessageSender != "" && d.Peer.Type == domain.PeerChat {
		preview = d.LastMessageSender + ": " + preview
	}

	ui.Row().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(68),
			s.PaddingX(12),
			s.Align(s.Center),
			s.Gap(10),
			s.Dynamic(func() s.Attr {
				if r.Selected() {
					return s.Background(colorRowSelected)
				}
				return s.Hover(s.Background(colorRowHover))
			}),
		)).
		OnClick(func() {
			mgr.SelectPeer(d.Peer)
		}).
		Children(func() {
			// Avatar circle with initials.
			ui.Box().Style(s.Of(
				s.Size(44, 44),
				s.NoShrink(true),
				s.Radius(22),
				s.Background(avatarColor),
				s.Align(s.Center),
				s.Justify(s.Center),
			)).Children(func() {
				ui.Text(d.Initials()).Style(s.Of(
					s.TextColor(s.Hex("#FFFFFF")),
					s.FontSize(14),
					s.FontWeight(s.Bold),
				))
			})

			// Title + preview column.
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(4), s.MinWidth(0))).Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
					titleText := d.Title
					if d.IsPinned {
						titleText = "📌 " + titleText
					}
					ui.Text(titleText).Style(s.Of(
						s.Grow(1),
						s.FontSize(14),
						s.FontWeight(s.Semibold),
						s.SingleLine(true),
						s.Ellipsis("…"),
					))
					ui.Text(formatShortTime(d.LastMessageAt)).Style(s.Of(
						s.NoShrink(true),
						s.FontSize(11),
						s.TextColor(s.Palette.TextMuted),
					))
				})

				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Text(preview).Style(s.Of(
						s.Grow(1),
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true),
						s.Ellipsis("…"),
					))
					if d.UnreadCount > 0 {
						ui.Badge(fmt.Sprintf("%d", d.UnreadCount)).Style(s.Of(
							s.NoShrink(true),
							s.Background(colorBrand),
							s.TextColor(s.Hex("#FFFFFF")),
						))
					}
				})
			})
		})
}

func formatShortTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("01-02")
}
