package tgview

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// chatPane renders the active conversation header, sync banner, virtualized message stream, and composer.
func chatPane(mgr *app.AccountManager) {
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

	hasPeer := ui.NewMemo(func() bool {
		return !mgr.State.ActivePeer.Get().IsZero()
	})

	hasBanner := ui.NewMemo(func() bool {
		return mgr.State.StatusBanner.Get() != ""
	})

	hasReply := ui.NewMemo(func() bool {
		return mgr.State.ReplyToID.Get() > 0
	})

	visibleMessages := ui.NewMemoFunc(func() []domain.Message {
		all := mgr.State.Messages.Get()
		if !mgr.State.ShowChatSearch.Get() {
			return all
		}
		q := strings.ToLower(strings.TrimSpace(mgr.State.ChatSearchQuery.Get()))
		if q == "" {
			return all
		}
		out := make([]domain.Message, 0, len(all))
		for _, m := range all {
			if strings.Contains(strings.ToLower(m.Text), q) || strings.Contains(strings.ToLower(m.SenderName), q) {
				out = append(out, m)
			}
		}
		return out
	}, nil)

	ui.Column().Style(styleChatPane).Children(func() {
		// Unified draggable chat header bar with Search SVG + Info SVG + unboxed window controls aligned at top-right.
		ui.Row().Style(s.Of(styleHeaderBar, s.Padding(0, 8, 0, 16), s.Gap(4))).DragWindow().Children(func() {
			ui.Show(hasPeer, func() {
				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
					ui.Text(func() string {
						if d := activeDialog.Get(); d != nil {
							return d.Title
						}
						return ""
					}).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.SingleLine(true)))

					ui.Text(func() string {
						d := activeDialog.Get()
						if d == nil {
							return ""
						}
						switch d.Peer.Type {
						case domain.PeerChannel:
							return fmt.Sprintf("频道 · %d 位订阅者", d.MemberCount)
						case domain.PeerChat:
							return fmt.Sprintf("群组 · %d 位成员", d.MemberCount)
						default:
							if d.IsOnline {
								return "在线"
							}
							if d.Username != "" {
								return "@" + d.Username
							}
							return "私聊"
						}
					}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})

				// Search SVG button placed immediately to the left of the Info SVG button.
				ui.ButtonBase().
					Label("搜索聊天记录").
					Tooltip("搜索当前会话消息").
					Style(s.Of(
						styleHeaderIconBtn,
						s.Dynamic(func() s.Attr {
							if mgr.State.ShowChatSearch.Get() {
								return s.Of(s.Background(colorHeaderBtnActive), s.TextColor(colorBrand))
							}
							return s.Of()
						}),
					)).
					OnClick(func() {
						next := !mgr.State.ShowChatSearch.Peek()
						mgr.State.ShowChatSearch.Set(next)
						if !next {
							mgr.State.ChatSearchQuery.Set("")
						}
					}).
					Children(func() {
						ui.Icon(svgChatSearch).Style(s.Size(16, 16))
					})

				// Info drawer toggle SVG button alongside the window controls.
				ui.ButtonBase().
					Label("会话详情").
					Tooltip(func() string {
						if mgr.State.ShowInfoDrawer.Get() {
							return "收起会话详情"
						}
						return "打开会话详情"
					}).
					Style(s.Of(
						styleHeaderIconBtn,
						s.Dynamic(func() s.Attr {
							if mgr.State.ShowInfoDrawer.Get() {
								return s.Of(s.Background(colorHeaderBtnActive), s.TextColor(colorBrand))
							}
							return s.Of()
						}),
					)).
					OnClick(func() {
						mgr.State.ShowInfoDrawer.Update(func(v bool) bool { return !v })
					}).
					Children(func() {
						ui.Icon(svgChatInfo).Style(s.Size(16, 16))
					})

				// Subtle divider between chat actions and window controls.
				ui.Box().Style(s.Of(
					s.Width(1),
					s.Height(16),
					s.NoShrink(true),
					s.MarginX(4),
					s.Background(s.Palette.Border),
				))
			}, func() {
				ui.Spacer()
			})

			// Unboxed window control buttons at the far top-right of the window.
			windowControls(mgr)
		})

		// Collapsible in-chat message search strip.
		ui.Show(func() bool {
			return hasPeer.Get() && mgr.State.ShowChatSearch.Get()
		}, func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Background(colorHeaderBg),
				s.BorderColor(s.Palette.Border),
				s.BorderWidth(s.Pad(0, 0, 1, 0)),
				s.Padding(8, 16),
				s.Align(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.SearchField(mgr.State.ChatSearchQuery).
					Placeholder("在当前会话中搜索消息…").
					Label("当前会话搜索框").
					Style(s.Grow(1))
				ui.Text(func() string {
					if strings.TrimSpace(mgr.State.ChatSearchQuery.Get()) == "" {
						return ""
					}
					return fmt.Sprintf("%d 条匹配", len(visibleMessages.Get()))
				}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				ui.Button("×").Label("关闭消息搜索").OnClick(func() {
					mgr.State.ShowChatSearch.Set(false)
					mgr.State.ChatSearchQuery.Set("")
				})
			})
		})

		// Optional connection / incremental sync status banner.
		ui.Show(hasBanner, func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Background(colorInfoBannerBg),
				s.Padding(6, 16),
				s.Align(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.Text(mgr.State.StatusBanner).Style(s.Of(
					s.FontSize(12),
					s.TextColor(colorBubbleText),
				))
			})
		})

		// Chat body + optional right info drawer underneath the top header.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0))).Children(func() {
				ui.Show(hasPeer, func() {
					// Virtualized message list with automatic FollowEnd.
					ui.List(visibleMessages, func(m domain.Message) int64 {
						return m.StableKey()
					}, func(m domain.Message, _ ui.ListRow) {
						messageBubbleRow(mgr, m)
					}).
						FollowEnd().
						EstimatedRowHeight(64).
						Label("消息记录").
						Style(s.Of(s.Width(s.Fill), s.Grow(1), s.Padding(12, 16)))

					// Optional reply quote bar above composer.
					ui.Show(hasReply, func() {
						ui.Row().Style(s.Of(
							s.Width(s.Fill),
							s.Background(colorHeaderBg),
							s.BorderColor(s.Palette.Border),
							s.BorderWidth(s.Pad(1, 0, 0, 0)),
							s.Padding(6, 16),
							s.Align(s.Center),
							s.Gap(10),
						)).Children(func() {
							ui.Box().Style(s.Of(s.Width(3), s.Height(24), s.Radius(2), s.Background(colorBrand)))
							ui.Column().Style(s.Of(s.Grow(1), s.Gap(1))).Children(func() {
								ui.Text("回复消息").Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(colorBrand)))
								ui.Text(mgr.State.ReplyPreview).Style(s.Of(
									s.FontSize(12),
									s.TextColor(s.Palette.TextMuted),
									s.SingleLine(true),
									s.Ellipsis("…"),
								))
							})
							ui.Button("×").Label("取消回复").OnClick(func() {
								mgr.ClearReply()
							})
						})
					})

					// Composer bar.
					ui.Row().Style(styleComposerBar).Label("消息输入栏").Children(func() {
						ui.TextInput(mgr.State.Draft).
							Placeholder("输入消息，按 Enter 发送…").
							OnSubmit(func() {
								mgr.SendDraft()
							}).
							Label("消息输入框").
							Style(s.Of(s.Grow(1)))

						ui.PrimaryButton("发送").
							Disabled(func() bool {
								return mgr.State.Draft.Get() == ""
							}).
							OnClick(func() {
								mgr.SendDraft()
							})
					})
				}, func() {
					// Empty state when no conversation is selected.
					ui.Column().Style(s.Of(
						s.Width(s.Fill),
						s.Height(s.Fill),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Gap(8),
					)).Children(func() {
						ui.Text("TelegramGO").Style(s.Of(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(colorBrand)))
						ui.Text("从左侧选择一个会话开始聊天，或通过左下角账号栏切换账号").Style(s.Of(
							s.FontSize(13),
							s.TextColor(s.Palette.TextMuted),
						))
					})
				})
			})

			// Collapsible chat info drawer aligned cleanly below the top-right window controls.
			infoDrawer(mgr)
		})
	})
}

func messageBubbleRow(mgr *app.AccountManager, m domain.Message) {
	c := ui.Current()
	justify := s.Start
	bubbleBg := colorBubbleIn
	if m.Outgoing {
		justify = s.End
		bubbleBg = colorBubbleOut
	}

	ui.Row().Style(s.Of(
		s.Width(s.Fill),
		s.Justify(justify),
		s.PaddingY(4),
	)).Children(func() {
		ui.Column().
			Style(s.Of(
				s.MaxWidth(540),
				s.Background(bubbleBg),
				s.Radius(14),
				s.Padding(8, 12),
				s.Gap(4),
			)).
			ContextMenu(func(menu *ui.Menu) {
				menu.Item("回复").OnClick(func() {
					mgr.SetReply(m)
				})
				menu.Item("复制文本").OnClick(func() {
					c.WriteClipboard(m.Text)
					c.Toast("已复制消息")
				})
			}).
			Children(func() {
				if !m.Outgoing && m.SenderName != "" {
					ui.Text(m.SenderName).Style(s.Of(
						s.FontSize(12),
						s.FontWeight(s.Semibold),
						s.TextColor(colorBrand),
					))
				}
				if m.ReplyPreview != "" {
					ui.Row().Style(s.Of(
						s.Padding(4, 8),
						s.Radius(6),
						s.Background(s.Palette.SurfaceHover),
						s.Gap(6),
					)).Children(func() {
						ui.Box().Style(s.Of(s.Width(2), s.Height(16), s.Background(colorBrand)))
						ui.Text(m.ReplyPreview).Style(s.Of(
							s.FontSize(11),
							s.TextColor(colorBubbleMuted),
							s.SingleLine(true),
							s.Ellipsis("…"),
						))
					})
				}
				ui.Text(m.Text).Style(s.Of(
					s.FontSize(14),
					s.TextColor(colorBubbleText),
				))
				ui.Row().Style(s.Of(s.Justify(s.End), s.Align(s.Center), s.Gap(4))).Children(func() {
					ui.Text(m.Date.Format("15:04")).Style(s.Of(
						s.FontSize(10),
						s.TextColor(colorBubbleMuted),
					))
					if m.Outgoing {
						ui.Text(statusGlyph(m.Status)).Style(s.Of(
							s.FontSize(10),
							s.TextColor(colorBrand),
						))
					}
				})
			})
	})
}

func statusGlyph(st domain.SendStatus) string {
	switch st {
	case domain.StatusSending:
		return "…"
	case domain.StatusRead:
		return "✓✓"
	case domain.StatusFailed:
		return "!"
	default:
		return "✓"
	}
}
