package tgview

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgEmojiSmiley = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9.5"/><circle cx="9" cy="9.5" r="1.2" fill="currentColor" stroke="none"/><circle cx="15" cy="9.5" r="1.2" fill="currentColor" stroke="none"/><path d="M8 13.8h8a4.2 4.2 0 0 1-8 0z"/></svg>`))
	svgMicrophone  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3.5" width="6" height="10.5" rx="3"/><path d="M5.8 11.2a6.2 6.2 0 0 0 12.4 0"/><line x1="12" y1="17.4" x2="12" y2="20.5"/></svg>`))
	svgSendPlane   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 3.5L14.5 20.5L11 13L3.5 9.5L21 3.5Z"/><line x1="21" y1="3.5" x2="11" y2="13"/></svg>`))
	svgChevronDown = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="6 9 12 15 18 9"/></svg>`))

	scrollEdgeTopBlur = glass.Blur{
		Radius: 10,
		Mask:   &ui.LinearGradient{From: s.RGB(0, 0, 0), To: s.Transparent, Angle: 180},
	}
	scrollEdgeBottomBlur = glass.Blur{
		Radius: 10,
		Mask:   &ui.LinearGradient{From: s.RGB(0, 0, 0), To: s.Transparent, Angle: 0},
	}
)

func dialogPtrEqual(a, b *domain.Dialog) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Peer == b.Peer &&
		a.Title == b.Title &&
		a.Username == b.Username &&
		a.AvatarColor == b.AvatarColor &&
		a.AvatarPhotoID == b.AvatarPhotoID &&
		a.AvatarFileKey == b.AvatarFileKey &&
		a.AvatarLocalPath == b.AvatarLocalPath &&
		a.FolderID == b.FolderID &&
		a.IsBot == b.IsBot &&
		a.IsBroadcast == b.IsBroadcast &&
		a.IsMegagroup == b.IsMegagroup &&
		a.NotJoined == b.NotJoined &&
		a.JoinRequest == b.JoinRequest &&
		a.JoinRequestSent == b.JoinRequestSent &&
		a.IsVerified == b.IsVerified &&
		a.IsMuted == b.IsMuted &&
		a.IsPinned == b.IsPinned &&
		a.IsOnline == b.IsOnline &&
		a.MemberCount == b.MemberCount &&
		a.UnreadCount == b.UnreadCount &&
		a.UnreadMark == b.UnreadMark
}

// chatPane renders the macOS Telegram-inspired atmospheric wallpaper chat canvas, frosted glass top header,
// progressive scroll-edge message stream, Liquid Glass floating capsule composer, and frosted info inspector.
func chatPane(mgr *app.AccountManager) {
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

	activeIsGroup := ui.NewMemo(func() bool {
		d := activeDialog.Get()
		return d != nil && d.IsGroup()
	})
	unreadSelector := ui.NewSelector(mgr.State.UnreadFirstMsgID)
	highlightSelector := ui.NewSelector(mgr.State.HighlightedMsgID)

	hasPeer := ui.NewMemo(func() bool {
		return !mgr.State.ActivePeer.Get().IsZero()
	})

	hasBanner := ui.NewMemo(func() bool {
		return mgr.State.StatusBanner.Get() != ""
	})

	canManualReconnect := ui.NewMemo(func() bool {
		st := mgr.State.Connection.Get()
		return st == domain.ConnError || st == domain.ConnDisconnected || st == domain.ConnConnecting
	})

	hasReply := ui.NewMemo(func() bool {
		return mgr.State.ReplyToID.Get() > 0
	})

	hasEdit := ui.NewMemo(func() bool {
		return mgr.State.EditingMsgID.Get() > 0
	})

	hasPendingFile := ui.NewMemo(func() bool {
		return mgr.State.PendingFilePath.Get() != ""
	})

	canJoinActivePeer := ui.NewMemo(func() bool {
		d := activeDialog.Get()
		return d != nil && d.CanJoin()
	})

	hasReplyKB := ui.NewMemo(func() bool {
		kb := mgr.State.ReplyKeyboard.Get()
		return kb != nil && len(kb.Rows) > 0
	})

	canSend := ui.NewMemo(func() bool {
		return strings.TrimSpace(mgr.State.Draft.Get()) != "" ||
			mgr.State.PendingFilePath.Get() != ""
	})

	// Use SQLite FTS5 + CJK local full-text search when in-chat search is active.
	visibleMessages := ui.NewMemoFunc(func() []domain.Message {
		all := mgr.State.Messages.Get()
		if !mgr.State.ShowChatSearch.Get() {
			return all
		}
		q := strings.TrimSpace(mgr.State.ChatSearchQuery.Get())
		if q == "" {
			return all
		}
		peer := mgr.State.ActivePeer.Get()
		if hits := mgr.SearchCachedMessages(peer, q); hits != nil {
			return hits
		}
		lowerQ := strings.ToLower(q)
		out := make([]domain.Message, 0, len(all))
		for _, m := range all {
			if strings.Contains(strings.ToLower(m.Text), lowerQ) || strings.Contains(strings.ToLower(m.SenderName), lowerQ) {
				out = append(out, m)
			}
		}
		return out
	}, nil)

	ui.Column().
		Style(s.Of(
			styleChatPane,
			s.Dynamic(func() s.Attr {
				if mgr.State.DragFileOver.Get() {
					return s.Of(s.BorderColor(colorBrand), s.BorderWidth(2))
				}
				return s.Of()
			}),
		)).
		Draw(drawChatWallpaper).
		OnFileDragOver(func(over bool) {
			if !mgr.State.ActivePeer.Peek().IsZero() && !canJoinActivePeer.Peek() {
				mgr.State.DragFileOver.Set(over)
			}
		}).
		OnFileDrop(func(files []string) {
			mgr.State.DragFileOver.Set(false)
			if len(files) > 0 && !mgr.State.ActivePeer.Peek().IsZero() && !canJoinActivePeer.Peek() {
				mgr.AttachFile(files[0])
			}
		}).
		Children(func() {
			// Unified frosted glass draggable chat header with Search + Info + unboxed window controls at top-right.
			headerBar := ui.Row().
				Style(s.Of(styleHeaderBar, s.Padding(0, 10, 0, 16), s.Gap(4))).
				DragWindow()
			applyFrostedSurface(headerBar, glassBlurHeader, colorHeaderBg, 0, false).Children(func() {
				ui.Show(hasPeer, func() {
					type headerAvatarKey struct {
						peer  domain.PeerKey
						title string
						color string
						fkey  string
						path  string
					}
					ui.DynamicOn(func() headerAvatarKey {
						d := activeDialog.Get()
						if d == nil {
							return headerAvatarKey{}
						}
						return headerAvatarKey{
							peer:  d.Peer,
							title: d.Title,
							color: d.AvatarColor,
							fkey:  d.AvatarFileKey,
							path:  d.AvatarLocalPath,
						}
					}, func(k headerAvatarKey) {
						if k.peer.IsZero() {
							return
						}
						peerAvatar(mgr, domain.Dialog{
							Peer:            k.peer,
							Title:           k.title,
							AvatarColor:     k.color,
							AvatarFileKey:   k.fkey,
							AvatarLocalPath: k.path,
						}, 36, 13, false)
					})
					ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Margin(0, 0, 0, 6))).Children(func() {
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
								var base string
								if d.IsGroup() {
									if d.MemberCount > 0 {
										base = fmt.Sprintf("群组 · %d 位成员", d.MemberCount)
									} else {
										base = "公开群组"
									}
								} else {
									if d.MemberCount > 0 {
										base = fmt.Sprintf("频道 · %d 位订阅者", d.MemberCount)
									} else {
										base = "频道"
									}
								}
								if d.NotJoined {
									if d.JoinRequestSent {
										return base + " · 等待入群审批"
									}
									return base + " · 未加入"
								}
								return base
							case domain.PeerChat:
								base := fmt.Sprintf("群组 · %d 位成员", d.MemberCount)
								if d.NotJoined {
									return base + " · 已退出"
								}
								return base
							default:
								if d.IsBot {
									if d.Username != "" {
										return "机器人 · @" + d.Username
									}
									return "机器人"
								}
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
						Tooltip("搜索当前会话消息 (SQLite FTS5)").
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

					// Delicate translucent hairline divider between chat actions and window controls.
					ui.Box().Style(s.Of(
						s.Width(1),
						s.Height(16),
						s.NoShrink(true),
						s.MarginX(4),
						s.Background(colorGlassHairline),
					))
				}, func() {
					ui.Spacer()
				})

				// Unboxed window control buttons at the far top-right of the window.
				windowControls(mgr)
			})

			// Collapsible frosted in-chat SQLite FTS5 message search strip.
			ui.Show(func() bool {
				return hasPeer.Get() && mgr.State.ShowChatSearch.Get()
			}, func() {
				searchStrip := ui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.BorderColor(colorGlassHairline),
					s.BorderWidth(s.Pad(0, 0, 1, 0)),
					s.Padding(8, 16),
					s.Align(s.Center),
					s.Gap(8),
				))
				applyFrostedSurface(searchStrip, glassBlurPanel, colorSubBarBg, 0, false).Children(func() {
					ui.SearchField(mgr.State.ChatSearchQuery).
						Placeholder("在当前会话中全文搜索消息…").
						Label("当前会话搜索框").
						Style(s.Of(s.Grow(1), s.Radius(10)))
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

			// Drag-and-drop frosted hint banner while dragging files over chat area.
			ui.Show(mgr.State.DragFileOver, func() {
				dragBar := ui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(8, 16),
					s.Align(s.Center),
					s.Justify(s.Center),
				))
				applyFrostedSurface(dragBar, glassBlurPanel, colorInfoBannerBg, 0, false).Children(func() {
					ui.Text("松开鼠标以添加图片或文件附件").Style(s.Of(
						s.FontSize(13),
						s.FontWeight(s.Semibold),
						s.TextColor(colorBrand),
					))
				})
			})

			// Optional frosted connection / incremental sync status banner with one-click manual reconnect.
			ui.Show(hasBanner, func() {
				statusBar := ui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(6, 16),
					s.Align(s.Center),
					s.Gap(10),
				))
				applyFrostedSurface(statusBar, glassBlurPanel, colorInfoBannerBg, 0, false).Children(func() {
					ui.Text(mgr.State.StatusBanner).Style(s.Of(
						s.Grow(1),
						s.MinWidth(0),
						s.FontSize(12),
						s.TextColor(colorBubbleText),
					))
					ui.Show(canManualReconnect, func() {
						ui.ButtonBase().
							Label("立即重连 MTProto").
							Tooltip("立即取消重连等待并重新建立 MTProto 连接").
							Style(s.Of(
								s.Height(24),
								s.PaddingX(10),
								s.Radius(12),
								s.NoShrink(true),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Background(colorBrand),
								s.Hover(s.Background(colorBrandHover)),
								s.TextColor(s.Hex("#FFFFFF")),
							)).
							OnClick(func() {
								mgr.ReconnectActiveAccount()
							}).
							Children(func() {
								ui.Text("立即重连").Style(s.Of(
									s.FontSize(11),
									s.FontWeight(s.Semibold),
									s.TextColor(s.Hex("#FFFFFF")),
								))
							})
					})
				})
			})

			// Non-blocking frosted bot callback / TG short-link notice banner at top of chat pane.
			botNoticeBanner(mgr)

			// Chat body + optional frosted right info drawer underneath the top header.
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
				ui.Column().Style(s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0))).Children(func() {
					ui.Show(hasPeer, func() {
						// Virtualized message list wrapped with progressive macOS scroll-edge blur strips,
						// unread jump positioning, bidirectional history pagination, and floating jump-to-latest control.
						msgScroll := ui.NewScrollState()
						ui.Box().
							Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).
							OnScroll(func(ev ui.ScrollEvent) bool {
								// Fires when msgList reaches the top (Y==0) and cannot scroll further upward.
								if !mgr.State.ShowChatSearch.Peek() &&
									mgr.State.HasMoreHistory.Peek() &&
									!mgr.State.LoadingOlderHistory.Peek() {
									_, dy := ev.Distance()
									if dy < 0 && msgScroll.Y() <= 160 {
										mgr.LoadOlderHistory()
									}
								}
								return false
							}).
							Children(func() {
								var msgList *ui.ListElement[domain.Message, int64]

								msgList = ui.List(visibleMessages, func(m domain.Message) int64 {
									return m.StableKey()
								}, func(m domain.Message, _ ui.ListRow) {
									messageBubbleRow(mgr, m, activeIsGroup.Peek(), unreadSelector, highlightSelector)
								}).
									FollowEnd().
									EstimatedRowHeight(72).
									NearEnd(8).
									EndReached(func(_ int) {
										if !mgr.State.ShowChatSearch.Peek() && mgr.State.HasNewerHistory.Peek() {
											mgr.LoadNewerHistory()
										}
									}).
									Label("消息记录").
									Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, 18)))

								msgList.TrackScroll(msgScroll)

								// Execute programmatic scroll instructions (jump to first unread, jump to post, hold place on prepend, jump to latest).
								ui.Watch(func() app.ChatScrollRequest {
									return mgr.State.ChatScrollReq.Get()
								}, func(req, prev app.ChatScrollRequest) {
									if req.Seq == 0 || req.Seq == prev.Seq || msgList == nil {
										return
									}
									if req.Peer != mgr.State.ActivePeer.Peek() {
										return
									}
									if req.HoldPlace {
										msgList.HoldPlace()
										return
									}
									msgs := visibleMessages.Peek()
									if req.TargetID == 0 {
										if len(msgs) > 0 {
											msgList.ScrollTo(len(msgs)-1, s.End)
										}
										msgList.ScrollToEnd()
										return
									}
									idx := -1
									for i, m := range msgs {
										if m.ID == req.TargetID {
											idx = i
											break
										}
										if idx < 0 && m.ID > req.TargetID {
											idx = i
										}
									}
									if idx >= 0 {
										msgList.HoldPlace()
										msgList.ScrollTo(idx, s.Start)
									}
								})

								// Track scroll position for upward scrollbar/wheel history loading and progressive read receipts.
								type scrollSnap struct {
									peer  domain.PeerKey
									y     int
									maxY  int
									count int
									atEnd bool
								}
								ui.Watch(func() scrollSnap {
									return scrollSnap{
										peer:  mgr.State.ActivePeer.Get(),
										y:     int(msgScroll.Y()),
										maxY:  int(msgScroll.MaxY()),
										count: len(visibleMessages.Get()),
										atEnd: msgList.AtEnd(),
									}
								}, func(cur, prev scrollSnap) {
									if cur.peer.IsZero() || msgList == nil || mgr.State.ShowChatSearch.Peek() {
										return
									}
									// Trigger older history fetch when user scrolls/drags scrollbar up near the top.
									if mgr.State.HasMoreHistory.Peek() && !mgr.State.LoadingOlderHistory.Peek() &&
										cur.maxY > 40 && prev.peer == cur.peer {
										crossedIntoTop := prev.y > 140 && cur.y <= 140
										draggedUpAtTop := cur.y < prev.y && cur.y <= 40
										if crossedIntoTop || draggedUpAtTop {
											mgr.LoadOlderHistory()
										}
									}
									// Mark messages up to the highest visible row as read progressively.
									msgs := visibleMessages.Peek()
									_, last := msgList.Visible()
									if last > 0 && len(msgs) > 0 {
										endIdx := min(last, len(msgs))
										var maxVisID int64
										for i := endIdx - 1; i >= 0; i-- {
											if msgs[i].ID > 0 {
												maxVisID = msgs[i].ID
												break
											}
										}
										if maxVisID > 0 || cur.atEnd {
											mgr.MarkVisibleRead(cur.peer, maxVisID, cur.atEnd)
										}
									}
								})

								// Top & bottom progressive Gaussian edge blurs (PassThrough keeps scrolling & clicks untouched).
								ui.Box().
									PassThrough(true).
									Material(scrollEdgeTopBlur).
									Style(s.Of(
										s.Position(s.Absolute),
										s.Top(0),
										s.Left(0),
										s.Right(0),
										s.Height(14),
									))
								ui.Box().
									PassThrough(true).
									Material(scrollEdgeBottomBlur).
									Style(s.Of(
										s.Position(s.Absolute),
										s.Bottom(0),
										s.Left(0),
										s.Right(0),
										s.Height(14),
									))

								// Top floating history pagination pill (shows spinner while fetching, or clickable trigger when scrolled to top).
								ui.Show(func() bool {
									if mgr.State.ShowChatSearch.Get() || len(visibleMessages.Get()) == 0 {
										return false
									}
									if mgr.State.LoadingOlderHistory.Get() {
										return true
									}
									return mgr.State.HasMoreHistory.Get() && msgScroll.MaxY() > 20 && msgScroll.Y() <= 48
								}, func() {
									ui.Row().
										PassThrough(true).
										Style(s.Of(
											s.Position(s.Absolute),
											s.Top(10),
											s.Left(0),
											s.Right(0),
											s.Justify(s.Center),
										)).
										Children(func() {
											ui.Show(mgr.State.LoadingOlderHistory, func() {
												ui.Row().
													Label("加载历史消息中").
													Material(glassMatPopover).
													Style(s.Of(
														s.Padding(5, 12),
														s.Radius(14),
														s.BorderColor(colorPopoverBorder),
														s.BorderWidth(1),
														shadowGlassControl,
														s.Align(s.Center),
														s.Gap(6),
													)).
													Children(func() {
														ui.Spinner()
														ui.Text("正在加载更早历史消息…").Style(s.Of(
															s.FontSize(11),
															s.TextColor(s.Palette.TextMuted),
														))
													})
											}, func() {
												ui.ButtonBase().
													Label("加载更早历史消息").
													Tooltip("点击或继续上滑加载更早的历史消息").
													Material(glassMatCircleBtn).
													Style(s.Of(
														s.Padding(5, 12),
														s.Radius(14),
														s.BorderColor(colorPopoverBorder),
														s.BorderWidth(1),
														shadowGlassControl,
														s.Align(s.Center),
														s.Justify(s.Center),
														s.Hover(s.Background(colorComposerPillHover)),
													)).
													OnClick(func() {
														mgr.LoadOlderHistory()
													}).
													Children(func() {
														ui.Text("↑ 加载更早历史消息").Style(s.Of(
															s.FontSize(11),
															s.FontWeight(s.Medium),
															s.TextColor(colorBrand),
														))
													})
											})
										})
								})

								// Floating bottom-right Apple Liquid Glass "Jump to Latest" button with unread count badge.
								ui.Show(func() bool {
									if mgr.State.ShowChatSearch.Get() || len(visibleMessages.Get()) == 0 {
										return false
									}
									return !msgList.AtEnd() || mgr.State.HasNewerHistory.Get()
								}, func() {
									ui.Column().Style(s.Of(
										s.Position(s.Absolute),
										s.Right(18),
										s.Bottom(16),
										s.Align(s.Center),
										s.Gap(4),
									)).Children(func() {
										ui.Show(func() bool {
											d := activeDialog.Get()
											return d != nil && d.UnreadCount > 0
										}, func() {
											ui.Box().Style(s.Of(
												s.Padding(2, 7),
												s.Radius(10),
												s.Background(colorBrand),
												shadowGlassControl,
												s.Align(s.Center),
												s.Justify(s.Center),
											)).Children(func() {
												ui.Text(func() string {
													d := activeDialog.Get()
													if d == nil || d.UnreadCount <= 0 {
														return ""
													}
													if d.UnreadCount > 999 {
														return "999+"
													}
													return fmt.Sprintf("%d", d.UnreadCount)
												}).Style(s.Of(
													s.FontSize(10),
													s.FontWeight(s.Bold),
													s.TextColor(s.Hex("#FFFFFF")),
												))
											})
										})

										ui.ButtonBase().
											Label("跳到最新消息").
											Tooltip("跳到最新消息").
											Material(glassMatCircleBtn).
											Style(s.Of(
												s.Size(40, 40),
												s.Radius(20),
												s.BorderColor(colorComposerPillBorder),
												s.BorderWidth(1),
												s.Align(s.Center),
												s.Justify(s.Center),
												s.TextColor(colorComposerIcon),
												shadowFloatingPanel,
												s.Hover(s.Background(colorComposerPillHover)),
											)).
											OnClick(func() {
												mgr.JumpToLatest()
											}).
											Children(func() {
												ui.Icon(svgChevronDown).Style(s.Size(20, 20))
											})
									})
								})
							})

						// Optional frosted edit mode bar above composer.
						ui.Show(hasEdit, func() {
							editBar := ui.Row().Style(s.Of(
								s.Width(s.Fill),
								s.BorderColor(colorGlassHairline),
								s.BorderWidth(s.Pad(1, 0, 0, 0)),
								s.Padding(6, 16),
								s.Align(s.Center),
								s.Gap(10),
							))
							applyFrostedSurface(editBar, glassBlurPanel, colorSubBarBg, 0, true).Children(func() {
								ui.Box().Style(s.Of(s.Width(3), s.Height(24), s.Radius(2), s.Background(colorSyncing)))
								ui.Column().Style(s.Of(s.Grow(1), s.Gap(1))).Children(func() {
									ui.Text("正在编辑消息").Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(colorSyncing)))
									ui.Text(mgr.State.EditingPreview).Style(s.Of(
										s.FontSize(12),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									))
								})
								ui.Button("×").Label("取消编辑").OnClick(func() {
									mgr.CancelEdit()
								})
							})
						})

						// Optional frosted reply quote bar above composer.
						ui.Show(hasReply, func() {
							replyBar := ui.Row().Style(s.Of(
								s.Width(s.Fill),
								s.BorderColor(colorGlassHairline),
								s.BorderWidth(s.Pad(1, 0, 0, 0)),
								s.Padding(6, 16),
								s.Align(s.Center),
								s.Gap(10),
							))
							applyFrostedSurface(replyBar, glassBlurPanel, colorSubBarBg, 0, true).Children(func() {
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

						// Optional frosted staged attachment preview bar above composer (from picker or drag-and-drop).
						ui.Show(hasPendingFile, func() {
							attachBar := ui.Row().Style(s.Of(
								s.Width(s.Fill),
								s.BorderColor(colorGlassHairline),
								s.BorderWidth(s.Pad(1, 0, 0, 0)),
								s.Padding(8, 16),
								s.Align(s.Center),
								s.Gap(10),
							))
							applyFrostedSurface(attachBar, glassBlurPanel, colorSubBarBg, 0, true).Children(func() {
								type stagedKey struct {
									path    string
									thumb   string
									isImg   bool
									isVideo bool
								}
								ui.DynamicOn(func() stagedKey {
									return stagedKey{
										path:    mgr.State.PendingFilePath.Get(),
										thumb:   mgr.State.PendingFileThumb.Get(),
										isImg:   mgr.State.PendingFileIsImg.Get(),
										isVideo: mgr.State.PendingFileIsVideo.Get(),
									}
								}, func(st stagedKey) {
									thumbPath, isImg, isVideo := st.thumb, st.isImg, st.isVideo
									if isImg || isVideo {
										var bmp *ui.Bitmap
										if thumbPath != "" {
											bmp, _ = mgr.LoadBitmap(thumbPath, 160)
										}
										w, h := float32(44), float32(44)
										if isVideo {
											w, h = 58, 42
										}
										ui.ButtonBase().
											Label("预览待发送附件").
											Tooltip("点击预览待发送媒体").
											Style(s.Of(
												s.Width(w),
												s.Height(h),
												s.NoShrink(true),
												s.Radius(9),
												s.Overflow(s.Clip),
												s.Background(colorMediaStageBg),
												s.BorderColor(colorPopoverBorder),
												s.BorderWidth(1),
												s.Align(s.Center),
												s.Justify(s.Center),
											)).
											OnClick(func() {
												mgr.OpenLightbox(mgr.State.PendingFilePath.Peek(), mgr.State.Draft.Peek())
											}).
											Children(func() {
												ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
													if bmp != nil {
														ui.Image(bmp).Fit(ui.Cover).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
													} else if isVideo {
														ui.Icon(svgVideoFilm).Style(s.Of(s.Size(20, 20), s.TextColor(s.Hex("#E2E8F0"))))
													} else {
														ui.Icon(svgPhoto).Style(s.Of(s.Size(20, 20), s.TextColor(colorBrand)))
													}
													if isVideo {
														ui.Box().
															Material(glassMatMediaClear).
															Style(s.Of(
																s.Position(s.Absolute),
																s.Size(22, 22),
																s.Radius(11),
																s.Align(s.Center),
																s.Justify(s.Center),
															)).Children(func() {
															ui.Icon(svgPlayTriangle).Style(s.Of(s.Size(11, 11), s.TextColor(s.Hex("#FFFFFF"))))
														})
													}
												})
											})
										return
									}
									ui.Icon(svgFileDoc).Style(s.Of(s.Size(20, 20), s.TextColor(colorBrand)))
								})
								ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))).Children(func() {
									ui.Text(mgr.State.PendingFileName).Style(s.Of(
										s.FontSize(12),
										s.FontWeight(s.Semibold),
										s.SingleLine(true),
										s.Ellipsis("…"),
									))
									ui.Text(func() string {
										if mgr.State.PendingFileIsVideo.Get() {
											return "已添加待发送视频，点击缩略图可先预览"
										}
										if mgr.State.PendingFileIsImg.Get() {
											return "已添加待发送图片，点击缩略图可先预览"
										}
										return "已添加待发送附件，可输入附带说明后点击发送"
									}).Style(s.Of(
										s.FontSize(11),
										s.TextColor(s.Palette.TextMuted),
									))
								})
								ui.Button("×").Label("移除附件").OnClick(func() {
									mgr.ClearPendingFile()
								})
							})
						})

						// Inline frosted slash-command autocomplete bar when typing "/...".
						slashCommandSuggestionsBar(mgr)

						// Collapsible frosted custom ReplyKeyboardMarkup panel above the 62-DIP composer bar.
						botReplyKeyboardPanel(mgr)

						// Frosted Composer bar (62 DIP height): displays macOS-style "加入群组 / 加入频道" action bar when
						// previewing an unjoined group/channel, or the Apple Liquid Glass message/voice composer once joined.
						composerRow := ui.Row().Style(styleComposerBar).Label("消息输入栏")
						applyFrostedSurface(composerRow, glassBlurHeader, colorComposerBarBg, 0, true).Children(func() {
							ui.Show(canJoinActivePeer, func() {
								joinPeerComposerBar(mgr, activeDialog)
							}, func() {
								ui.Show(mgr.State.RecordingVoice, func() {
									voiceRecordingComposerBar(mgr)
								}, func() {
									emojiOpen := ui.NewSignal(false)
									var emojiAnchor ui.Element
									var inputEl *ui.TextInputElement

									// Left circular Liquid Glass attachment button.
									ui.ButtonBase().
										Label("添加附件").
										Tooltip("发送图片或文件（也支持直接拖拽文件到聊天区）").
										Material(glassMatCircleBtn).
										Style(styleComposerCircleBtn).
										OnClick(func() {
											pickAndAttachFile(mgr)
										}).
										Children(func() {
											ui.Icon(svgPaperclip).Style(s.Size(20, 20))
										})

									// Optional Telegram Bot command menu button & upward Liquid Glass command popover.
									botMenuButtonAndPopover(mgr)

									// Center rounded Apple Liquid Glass capsule containing borderless TextInput + optional ReplyKB toggle + Emoji button.
									ui.Row().
										Material(glassMatPill).
										Style(styleComposerPill).
										Label("胶囊消息框").
										Children(func() {
											inputEl = ui.TextInputBase(mgr.State.Draft).
												Placeholder(func() string {
													if mgr.State.EditingMsgID.Get() > 0 {
														return "编辑消息内容..."
													}
													if mgr.State.PendingFilePath.Get() != "" {
														return "添加图片/文件说明..."
													}
													if kb := mgr.State.ReplyKeyboard.Get(); kb != nil && kb.Placeholder != "" {
														return kb.Placeholder
													}
													return "输入消息..."
												}).
												OnSubmit(func() {
													mgr.SendDraft()
												})
											inputEl.
												Label("消息输入框").
												Style(s.Of(
													s.Grow(1),
													s.MinWidth(0),
													s.Padding(9, 2),
													s.Overflow(s.Clip),
													s.Cursor(s.CursorText),
													s.FontSize(14),
													s.Background(s.Transparent),
													s.TextColor(colorBubbleText),
													s.PlaceholderColor(colorComposerPlaceholder),
													s.CaretColor(colorBrand),
												))

											ui.Show(hasReplyKB, func() {
												ui.ButtonBase().
													Label("切换回复键盘").
													Tooltip(func() string {
														if mgr.State.ShowReplyKeyboard.Get() {
															return "收起机器人快捷键盘"
														}
														return "展开机器人快捷键盘"
													}).
													Style(s.Of(
														s.Size(32, 32),
														s.NoShrink(true),
														s.Radius(16),
														s.Align(s.Center),
														s.Justify(s.Center),
														s.Dynamic(func() s.Attr {
															if mgr.State.ShowReplyKeyboard.Get() {
																return s.Of(
																	s.Background(colorHeaderBtnActive),
																	s.TextColor(colorBrand),
																)
															}
															return s.Of(
																s.TextColor(colorComposerPlaceholder),
																s.Hover(s.Of(
																	s.Background(colorHeaderBtnHover),
																	s.TextColor(colorComposerIcon),
																)),
															)
														}),
													)).
													OnClick(func() {
														mgr.ToggleReplyKeyboard()
													}).
													Children(func() {
														ui.Icon(svgBotKeyboard).Style(s.Size(20, 20))
													})
											})

											ui.ButtonBase().
												Ref(&emojiAnchor).
												Label("表情符号").
												Tooltip("插入 Emoji 表情").
												Style(s.Of(
													s.Size(32, 32),
													s.NoShrink(true),
													s.Radius(16),
													s.Align(s.Center),
													s.Justify(s.Center),
													s.Dynamic(func() s.Attr {
														if emojiOpen.Get() {
															return s.Of(
																s.Background(colorHeaderBtnActive),
																s.TextColor(colorBrand),
															)
														}
														return s.Of(
															s.TextColor(colorComposerPlaceholder),
															s.Hover(s.Of(
																s.Background(colorHeaderBtnHover),
																s.TextColor(colorComposerIcon),
															)),
														)
													}),
												)).
												OnClick(func() {
													emojiOpen.Set(!emojiOpen.Peek())
												}).
												Children(func() {
													ui.Icon(svgEmojiSmiley).Style(s.Size(22, 22))
												})
										})

									// Upward Apple Liquid Glass Emoji Picker Popover anchored to the smiley button.
									emojiPickerPopover(emojiAnchor, emojiOpen, func(emoji string) {
										if inputEl != nil {
											cur := mgr.State.Draft.Peek()
											start, end := inputEl.TextSelection()
											if cur != "" && start == 0 && end == 0 {
												n := utf8.RuneCountInString(cur)
												inputEl.ReplaceText(n, n, emoji)
											} else {
												inputEl.ReplaceText(start, end, emoji)
											}
											return
										}
										mgr.State.Draft.Update(func(cur string) string {
											return cur + emoji
										})
									})

									// Right circular Liquid Glass action button: Microphone when empty, Apple Blue Liquid Glass Send when ready.
									ui.Show(canSend, func() {
										ui.ButtonBase().
											Label(func() string {
												if mgr.State.EditingMsgID.Get() > 0 {
													return "保存消息"
												}
												return "发送消息"
											}).
											Tooltip(func() string {
												if mgr.State.EditingMsgID.Get() > 0 {
													return "保存编辑 (Enter)"
												}
												return "发送消息 (Enter)"
											}).
											Material(glassMatAccentBtn).
											Style(styleComposerSendCircleBtn).
											OnClick(func() {
												mgr.SendDraft()
											}).
											Children(func() {
												ui.Icon(func() *ui.SVG {
													if mgr.State.EditingMsgID.Get() > 0 {
														return svgCheckmark
													}
													return svgSendPlane
												}).Style(s.Size(19, 19))
											})
									}, func() {
										ui.ButtonBase().
											Label("语音消息").
											Tooltip("点击开始录制语音消息（Ogg Opus）").
											Material(glassMatCircleBtn).
											Style(styleComposerCircleBtn).
											OnClick(func() {
												mgr.StartVoiceRecording()
											}).
											Children(func() {
												ui.Icon(svgMicrophone).Style(s.Size(20, 20))
											})
									})
								})
							})
						})
					}, func() {
						// macOS Telegram signature centered floating Liquid Glass empty-state capsule.
						ui.Column().Style(s.Of(
							s.Width(s.Fill),
							s.Height(s.Fill),
							s.Align(s.Center),
							s.Justify(s.Center),
						)).Children(func() {
							ui.Column().
								Material(glassMatPopover).
								Style(s.Of(
									s.Padding(18, 28),
									s.Radius(20),
									s.BorderColor(colorPopoverBorder),
									s.BorderWidth(1),
									shadowFloatingPanel,
									s.Align(s.Center),
									s.Gap(6),
								)).
								Children(func() {
									ui.Text("TelegramGO").Style(s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(colorBrand)))
									ui.Text("从左侧选择一个会话开始聊天，或通过左上角账号栏切换账号").Style(s.Of(
										s.FontSize(13),
										s.TextColor(s.Palette.TextMuted),
									))
								})
						})
					})
				})

				// Collapsible frosted glass chat info drawer aligned cleanly below the top-right window controls.
				infoDrawer(mgr)
			})
		})
}

func messageBubbleRow(
	mgr *app.AccountManager,
	m domain.Message,
	isGroup bool,
	unreadSel *ui.Selector[int64],
	highlightSel *ui.Selector[int64],
) {
	c := ui.Current()
	justify := s.Start
	colAlign := s.Start
	bubbleBg := colorBubbleIn
	bubbleBorder := colorBubbleInBorder
	if m.Outgoing {
		justify = s.End
		colAlign = s.End
		bubbleBg = colorBubbleOut
		bubbleBorder = colorBubbleOutBorder
	}
	showSenderAvatar := !m.Outgoing && (isGroup || m.Peer.Type == domain.PeerChat || (m.Peer.Type == domain.PeerChannel && m.EffectiveSenderPeer().Type == domain.PeerUser))
	senderNameColor := colorBrand
	if showSenderAvatar {
		senderNameColor = parseHexOrBrand(m.EffectiveSenderColor())
	}

	hasInline := m.ReplyMarkup != nil && m.ReplyMarkup.Kind == domain.MarkupInline && len(m.ReplyMarkup.Rows) > 0
	wrapperAttrs := []s.Attr{s.MaxWidth(540)}
	if hasInline {
		wrapperAttrs = append(wrapperAttrs, s.MinWidth(280), s.Align(s.Stretch))
	} else {
		wrapperAttrs = append(wrapperAttrs, s.Align(colAlign))
	}

	ui.Column().Style(s.Of(s.Width(s.Fill))).Children(func() {
		ui.Show(func() bool {
			return m.ID > 0 && !mgr.State.ShowChatSearch.Get() && unreadSel.Is(m.ID)
		}, func() {
			ui.Row().
				Label("未读消息分隔条").
				Style(s.Of(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(10),
					s.Padding(8, 6),
				)).
				Children(func() {
					ui.Box().Style(s.Of(s.Grow(1), s.Height(1), s.Background(colorRowSelectedRing)))
					ui.Box().
						Material(glassMatPopover).
						Style(s.Of(
							s.Padding(3, 12),
							s.Radius(12),
							s.BorderColor(colorRowSelectedRing),
							s.BorderWidth(1),
							s.Align(s.Center),
							s.Justify(s.Center),
						)).
						Children(func() {
							ui.Text("未读消息").Style(s.Of(
								s.FontSize(11),
								s.FontWeight(s.Semibold),
								s.TextColor(colorBrand),
							))
						})
					ui.Box().Style(s.Of(s.Grow(1), s.Height(1), s.Background(colorRowSelectedRing)))
				})
		})

		ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Justify(justify),
			s.Align(s.End),
			s.Gap(8),
			s.PaddingY(3),
		)).Children(func() {
			if showSenderAvatar {
				messageSenderAvatar(mgr, m, 32)
			}

			ui.Column().Style(s.Of(wrapperAttrs...)).Children(func() {
				ui.Column().
					Style(s.Of(
						s.MaxWidth(540),
						s.Background(bubbleBg),
						s.Radius(16),
						s.Padding(8, 12),
						s.Gap(5),
						shadowBubble,
						s.Dynamic(func() s.Attr {
							if m.ID > 0 && highlightSel.Is(m.ID) {
								return s.Of(s.BorderColor(colorHighlightRing), s.BorderWidth(2))
							}
							return s.Of(s.BorderColor(bubbleBorder), s.BorderWidth(1))
						}),
					)).
					ContextMenu(func(menu *ui.Menu) {
						menu.Item("回复").OnClick(func() {
							mgr.SetReply(m)
						})
						if m.Outgoing && m.ID > 0 {
							menu.Item("编辑消息").OnClick(func() {
								mgr.StartEdit(m)
							})
						}
						if m.Text != "" {
							menu.Item("复制文本").OnClick(func() {
								c.WriteClipboard(m.Text)
								c.Toast("已复制消息")
							})
						}
						if m.Media != nil && m.Media.IsPreviewableImage() {
							menu.Item("预览图片").OnClick(func() {
								mgr.OpenMediaLightbox(m)
							})
						}
						if m.Media != nil && m.Media.IsPreviewableVideo() {
							menu.Item("播放视频预览").OnClick(func() {
								mgr.OpenMediaLightbox(m)
							})
						}
						if m.Media != nil && m.Media.IsVoice() {
							menu.Item("播放 / 暂停语音").OnClick(func() {
								mgr.TogglePlayVoice(m)
							})
						}
						if m.Media != nil {
							menu.Item("保存到下载文件夹").OnClick(func() {
								mgr.DownloadFileToDownloads(m)
							})
						}
						menu.Separator()
						menu.Item("删除消息").Danger().OnClick(func() {
							mgr.DeleteMessage(m)
						})
					}).
					Children(func() {
						if !m.Outgoing && m.SenderName != "" {
							ui.Text(m.SenderName).Style(s.Of(
								s.FontSize(12),
								s.FontWeight(s.Semibold),
								s.TextColor(senderNameColor),
							))
						}
						if m.ReplyPreview != "" {
							ui.Row().Style(s.Of(
								s.Padding(5, 9),
								s.Radius(8),
								s.Background(colorInfoBannerBg),
								s.Gap(7),
							)).Children(func() {
								ui.Box().Style(s.Of(s.Width(2.5), s.Height(16), s.Radius(2), s.Background(colorBrand)))
								ui.Text(m.ReplyPreview).Style(s.Of(
									s.FontSize(11),
									s.TextColor(colorBubbleMuted),
									s.SingleLine(true),
									s.Ellipsis("…"),
								))
							})
						}

						mediaBubbleContent(mgr, m)
						richMessageBody(mgr, m.Text, m.Entities)

						ui.Row().Style(s.Of(s.Justify(s.End), s.Align(s.Center), s.Gap(4))).Children(func() {
							if m.Edited() {
								ui.Text("已编辑").Style(s.Of(
									s.FontSize(10),
									s.Italic(true),
									s.TextColor(colorBubbleMuted),
								))
							}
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

				inlineKeyboardMarkup(mgr, m)
			})
		})
	})
}

// messageSenderAvatar renders a circular member avatar next to incoming group/supergroup bubbles.
// It reactively swaps from colored initials to the real Telegram profile photo once downloaded and decoded
// in the background, without rebuilding the surrounding message list.
func messageSenderAvatar(mgr *app.AccountManager, m domain.Message, size float32) {
	avatarColor := parseHexOrBrand(m.EffectiveSenderColor())
	initials := m.SenderInitials()
	fileKey := m.SenderAvatarFileKey
	fallbackPath := m.SenderAvatarLocalPath
	senderName := strings.TrimSpace(m.SenderName)
	label := "成员头像"
	if senderName != "" {
		label = "成员头像 " + senderName
	}
	maxSide := int(size * 2)

	type senderAvatarState struct {
		path string
		bmp  *ui.Bitmap
	}

	ui.Box().
		Label(label).
		Tooltip(senderName).
		Style(s.Of(
			s.Width(size),
			s.Height(size),
			s.NoShrink(true),
			s.Radius(size/2),
			s.Overflow(s.Clip),
			s.Background(avatarColor),
			s.BorderColor(s.LightDark(s.RGBA(255, 255, 255, 0.72), s.RGBA(255, 255, 255, 0.14))),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).
		Children(func() {
			ui.DynamicOn(func() senderAvatarState {
				_ = mgr.State.AvatarVersion.Get()
				_ = mgr.State.BitmapVersion.Get()
				path := mgr.ResolveAvatarPath(fileKey, fallbackPath)
				if path == "" {
					return senderAvatarState{}
				}
				return senderAvatarState{
					path: path,
					bmp:  mgr.LoadBitmapAsync(path, maxSide),
				}
			}, func(st senderAvatarState) {
				if st.bmp != nil {
					ui.Image(st.bmp).
						Fit(ui.Cover).
						Label("成员头像图片 " + senderName).
						Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
					return
				}
				ui.Text(initials).Style(s.Of(
					s.TextColor(s.Hex("#FFFFFF")),
					s.FontSize(size*0.38),
					s.FontWeight(s.Bold),
				))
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

// joinPeerComposerBar renders the bottom Apple Liquid Glass "加入群组 / 加入频道 / 申请加入"
// action bar inside the 62-DIP composer slot when previewing an unjoined public group or channel.
func joinPeerComposerBar(mgr *app.AccountManager, activeDialog *ui.Memo[*domain.Dialog]) {
	ui.Row().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).
		Children(func() {
			ui.ButtonBase().
				Label("加入当前群组").
				Tooltip(func() string {
					if d := activeDialog.Get(); d != nil {
						return d.JoinActionLabel()
					}
					return "加入群组"
				}).
				Disabled(func() bool {
					if mgr.State.JoiningPeer.Get() {
						return true
					}
					d := activeDialog.Get()
					return d == nil || d.JoinRequestSent
				}).
				Style(s.Of(
					s.MinWidth(220),
					s.Height(40),
					s.PaddingX(26),
					s.Radius(20),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(8),
					s.Cursor(s.CursorPointer),
					shadowGlassControl,
					s.Dynamic(func() s.Attr {
						d := activeDialog.Get()
						if d != nil && d.JoinRequestSent {
							return s.Of(
								s.Background(colorGroupedCardBg),
								s.BorderColor(colorGroupedCardBorder),
								s.BorderWidth(1),
								s.TextColor(colorSyncing),
							)
						}
						return s.Of(
							s.Background(colorBrand),
							s.BorderColor(s.LightDark(s.RGBA(255, 255, 255, 0.35), s.RGBA(255, 255, 255, 0.18))),
							s.BorderWidth(1),
							s.TextColor(s.Hex("#FFFFFF")),
							s.Hover(s.Background(colorBrandHover)),
						)
					}),
				)).
				OnClick(func() {
					mgr.JoinActivePeer()
				}).
				Children(func() {
					ui.Show(mgr.State.JoiningPeer, func() {
						ui.Spinner()
						ui.Text("正在加入…").Style(s.Of(
							s.FontSize(14),
							s.FontWeight(s.Semibold),
							s.TextColor(s.Hex("#FFFFFF")),
						))
					}, func() {
						ui.Show(func() bool {
							d := activeDialog.Get()
							return d == nil || !d.JoinRequestSent
						}, func() {
							ui.Icon(svgUserPlus).Style(s.Of(
								s.Size(17, 17),
								s.NoShrink(true),
								s.TextColor(s.Hex("#FFFFFF")),
							))
						})
						ui.Text(func() string {
							if d := activeDialog.Get(); d != nil {
								return d.JoinActionLabel()
							}
							return "加入群组"
						}).Style(s.Of(
							s.FontSize(14),
							s.FontWeight(s.Semibold),
							s.SingleLine(true),
							s.Dynamic(func() s.Attr {
								if d := activeDialog.Get(); d != nil && d.JoinRequestSent {
									return s.TextColor(colorSyncing)
								}
								return s.TextColor(s.Hex("#FFFFFF"))
							}),
						))
					})
				})
		})
}
