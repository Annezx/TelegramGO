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

// dialogSidebar renders a macOS Telegram-inspired frosted translucent sidebar with
// native vibrancy pass-through, search & TG short-link bar, folder tabs, inset rounded dialog rows, and bottom account dock.
func dialogSidebar(mgr *app.AccountManager) {
	vibrant := ui.Current().Vibrancy()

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

	ui.Column().
		Style(styleSidebar).
		MaterialFunc(func() ui.Material {
			if vibrant.Get() {
				return nil
			}
			return glassBlurSidebar
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if vibrant.Peek() {
				p.Fill(r, colorSidebarVibrantBg, 0)
			} else {
				p.Fill(r, colorSidebarFallbackBg, 0)
			}
		}).
		Children(func() {
			// Seamless macOS-style top account header (draggable window region).
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Height(58),
				s.NoShrink(true),
				s.Padding(0, 14, 0, 16),
				s.Align(s.Center),
				s.Gap(10),
			)).DragWindow().Children(func() {
				ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
					ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
						ui.Text(activeAccountName).Style(s.Of(
							s.FontSize(15),
							s.FontWeight(s.Bold),
							s.SingleLine(true),
						))
						if mgr.IsMockMode() {
							ui.Text("演示").Style(s.Of(
								s.FontSize(10),
								s.FontWeight(s.Semibold),
								s.Padding(1, 6),
								s.Radius(6),
								s.Background(colorInfoBannerBg),
								s.TextColor(colorBrand),
							))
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

			// Translucent Search field, TG short-link quick-open pill, & macOS segmented folder tabs.
			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(2, 12, 10, 12),
				s.Gap(8),
				s.BorderColor(colorGlassHairline),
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
					Style(s.Of(
						s.Width(s.Fill),
						s.Radius(10),
					))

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
							s.Radius(10),
							s.Background(colorInfoBannerBg),
							s.BorderColor(colorRowSelectedRing),
							s.BorderWidth(1),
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

			// Virtualized dialog list with macOS inset rounded selection pills.
			ui.List(filtered, func(d domain.Dialog) domain.PeerKey {
				return d.Peer
			}, func(d domain.Dialog, r ui.ListRow) {
				dialogRow(mgr, d, r)
			}).
				Select(mgr.State.ActivePeer).
				SelectionColor(s.Transparent).
				SelectionTextColor(colorRowSelectedText).
				RowHeight(68).
				Label("会话列表").
				RowLabel(func(d domain.Dialog) string { return d.Title }).
				Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingY(4)))

			// Bottom frosted account switcher bar (aligned 62 DIP height with right composer bar).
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

	// Outer padded frame gives macOS Telegram's signature floating inset rounded row cards.
	ui.Box().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(68),
			s.Padding(2, 8),
		)).
		Children(func() {
			ui.Row().
				Label(d.Title).
				Style(s.Of(
					s.Width(s.Fill),
					s.Height(64),
					s.PaddingX(10),
					s.Radius(12),
					s.Align(s.Center),
					s.Gap(10),
					s.Dynamic(func() s.Attr {
						if r.Selected() {
							return s.Of(
								s.Background(colorRowSelected),
								s.BorderColor(colorRowSelectedRing),
								s.BorderWidth(1),
								shadowSelectedPill,
							)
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

					// Title + preview column with crisp high-contrast ink on frosted selected pills.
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
									s.Padding(1, 5),
									s.Radius(5),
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
								ui.Box().Style(s.Of(
									s.NoShrink(true),
									s.MinWidth(20),
									s.Height(19),
									s.PaddingX(6),
									s.Radius(10),
									s.Background(colorBrand),
									s.Align(s.Center),
									s.Justify(s.Center),
								)).Children(func() {
									ui.Text(fmt.Sprintf("%d", d.UnreadCount)).Style(s.Of(
										s.FontSize(11),
										s.FontWeight(s.Semibold),
										s.TextColor(s.Hex("#FFFFFF")),
									))
								})
							}
						})
					})
				})
		})
}

// peerAvatar renders a circular profile image for a dialog peer when cached locally,
// with a subtle glass hairline rim and graceful colored initials fallback.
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
			s.BorderColor(s.LightDark(s.RGBA(255, 255, 255, 0.72), s.RGBA(255, 255, 255, 0.14))),
			s.BorderWidth(1),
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
				s.BorderColor(s.LightDark(s.Hex("#FFFFFF"), s.Hex("#18202C"))),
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
