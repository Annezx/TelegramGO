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

		// Search box, TG short-link quick-open banner, & folder segmented tabs.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Gap(8),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 1, 0)),
		)).Children(func() {
			ui.SearchField(mgr.State.SearchQuery).
				Placeholder("搜索会话、@用户名 或 t.me / tg:// 短链…").
				OnSubmit(func() {
					q := strings.TrimSpace(mgr.State.SearchQuery.Peek())
					if q != "" && mgr.OpenTGLink(q) {
						mgr.State.SearchQuery.Set("")
					}
				}).
				Label("搜索会话").
				Style(s.Width(s.Fill))

			isQueryTGLink := ui.NewMemo(func() bool {
				return domain.IsTGLink(mgr.State.SearchQuery.Get())
			})
			ui.Show(isQueryTGLink, func() {
				ui.ButtonBase().
					Label("打开 Telegram 短链").
					Tooltip("在 TelegramGO 中直接解析并打开该短链").
					Style(s.Of(
						s.Width(s.Fill),
						s.Padding(7, 10),
						s.Radius(8),
						s.Background(colorInfoBannerBg),
						s.TextColor(colorBrand),
						s.Align(s.Center),
						s.Gap(8),
						s.Hover(s.Background(colorRowSelected)),
					)).
					OnClick(func() {
						q := strings.TrimSpace(mgr.State.SearchQuery.Peek())
						if q != "" && mgr.OpenTGLink(q) {
							mgr.State.SearchQuery.Set("")
						}
					}).
					Children(func() {
						ui.Icon(svgLinkChain).Style(s.Of(s.Size(15, 15), s.NoShrink(true)))
						ui.Text(func() string {
							return "打开短链：" + strings.TrimSpace(mgr.State.SearchQuery.Get())
						}).Style(s.Of(
							s.Grow(1),
							s.MinWidth(0),
							s.FontSize(12),
							s.FontWeight(s.Semibold),
							s.SingleLine(true),
							s.Ellipsis("…"),
						))
					})
			})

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
			SelectionColor(colorRowSelected).
			SelectionTextColor(colorRowSelectedText).
			RowHeight(68).
			Label("会话列表").
			RowLabel(func(d domain.Dialog) string { return d.Title }).
			Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)))

		// Bottom account switcher bar (with upward Popover & Settings button).
		accountBottomBar(mgr)
	})
}

func dialogRow(mgr *app.AccountManager, d domain.Dialog, r ui.ListRow) {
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
			// Circular peer avatar (real Telegram profile photo when cached, initials fallback otherwise).
			peerAvatar(mgr, d, 44, 14, true)

			// Title + preview column with explicit high-contrast colors on selected rows.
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
						s.Dynamic(func() s.Attr {
							if r.Selected() {
								return s.TextColor(colorRowSelectedText)
							}
							return s.TextColor(colorBubbleText)
						}),
					))
					if d.IsBot {
						ui.Text("BOT").Style(s.Of(
							s.NoShrink(true),
							s.FontSize(9),
							s.FontWeight(s.Bold),
							s.Padding(1, 4),
							s.Radius(4),
							s.Background(colorInlinePrimaryBg),
							s.TextColor(colorInlinePrimaryTxt),
						))
					}
					ui.Text(formatShortTime(d.LastMessageAt)).Style(s.Of(
						s.NoShrink(true),
						s.FontSize(11),
						s.Dynamic(func() s.Attr {
							if r.Selected() {
								return s.TextColor(colorRowSelectedMuted)
							}
							return s.TextColor(colorBubbleMuted)
						}),
					))
				})

				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Text(preview).Style(s.Of(
						s.Grow(1),
						s.FontSize(12),
						s.SingleLine(true),
						s.Ellipsis("…"),
						s.Dynamic(func() s.Attr {
							if r.Selected() {
								return s.TextColor(colorRowSelectedMuted)
							}
							return s.TextColor(colorBubbleMuted)
						}),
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

// peerAvatar renders a circular profile image for a dialog peer when cached locally,
// falling back gracefully to a colored circle with initials.
func peerAvatar(mgr *app.AccountManager, d domain.Dialog, size float32, fontSize float32, showOnline bool) {
	avatarColor := parseHexOrBrand(d.AvatarColor)
	var bmp *ui.Bitmap
	if d.AvatarLocalPath != "" {
		bmp, _ = mgr.LoadBitmap(d.AvatarLocalPath, int(size*2))
	}

	ui.Box().Style(s.Of(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
	)).Children(func() {
		ui.Box().Style(s.Of(
			s.Width(size),
			s.Height(size),
			s.Radius(size/2),
			s.Overflow(s.Clip),
			s.Background(avatarColor),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).Children(func() {
			if bmp != nil {
				ui.Image(bmp).
					Fit(ui.Cover).
					Label("会话头像 " + d.Title).
					Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
			} else {
				ui.Text(d.Initials()).Style(s.Of(
					s.TextColor(s.Hex("#FFFFFF")),
					s.FontSize(fontSize),
					s.FontWeight(s.Bold),
				))
			}
		})

		if showOnline && d.IsOnline {
			ui.Box().Style(s.Of(
				s.Position(s.Absolute),
				s.Right(0),
				s.Bottom(0),
				s.Size(12, 12),
				s.Radius(6),
				s.Background(colorOnline),
				s.BorderColor(colorSidebarBg),
				s.BorderWidth(2),
			))
		}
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
