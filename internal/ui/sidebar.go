package tgview

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgSidebarSearch = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.2"/><line x1="12.1" y1="12.1" x2="15.8" y2="15.8"/></svg>`))
	svgArchiveBox    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="3.2" width="15" height="3.6" rx="1"/><path d="M4 6.8v9a1.4 1.4 0 0 0 1.4 1.4h9.2A1.4 1.4 0 0 0 16 15.8v-9"/><line x1="8" y1="10.6" x2="12" y2="10.6"/></svg>`))
	svgUnarchiveBox  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="3.2" width="15" height="3.6" rx="1"/><path d="M4 6.8v9a1.4 1.4 0 0 0 1.4 1.4h9.2A1.4 1.4 0 0 0 16 15.8v-9"/><path d="M10 14V9.4"/><path d="M7.8 11.4L10 9.2l2.2 2.2"/></svg>`))
	svgBackArrow     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M11.2 4.2L6.4 9l4.8 4.8"/></svg>`))
	svgMenuPin       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M12.6 3.4l4 4-1.4 1.4-1.2-.4-2.8 2.8.6 2.6-1.4 1.4-2.8-2.8-3.8 3.8-.6-.6 3.8-3.8-2.8-2.8 1.4-1.4 2.6.6 2.8-2.8-.4-1.2z"/></svg>`))
	svgMenuUnread    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 5.5h13a1.5 1.5 0 0 1 1.5 1.5v7a1.5 1.5 0 0 1-1.5 1.5h-9l-3.5 2.5v-2.5h-.5A1.5 1.5 0 0 1 2 14V7a1.5 1.5 0 0 1 1.5-1.5z"/><circle cx="14.5" cy="6" r="2.6" fill="currentColor" stroke="none"/></svg>`))
	svgMenuCheck     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 10.5l3.6 3.6 8.4-8.4"/><path d="M9.5 14.1l6.8-6.8"/></svg>`))
	svgMenuBell      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M14.8 13.5H5.2l1.2-1.8V8.5a3.6 3.6 0 0 1 7.2 0v3.2l1.2 1.8z"/><path d="M8.4 15.8a1.7 1.7 0 0 0 3.2 0"/></svg>`))
	svgMenuBellOff   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M6.4 8.5v3.2l-1.2 1.8h7.4"/><path d="M8.6 5.2a3.6 3.6 0 0 1 5 3.3v2.1"/><path d="M8.4 15.8a1.7 1.7 0 0 0 3.2 0"/><line x1="3.2" y1="3.2" x2="16.8" y2="16.8"/></svg>`))
	svgMenuClear     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 15.5h11"/><path d="M7.2 15.5l7.4-7.4a1.6 1.6 0 0 0 0-2.3l-1.8-1.8a1.6 1.6 0 0 0-2.3 0L3.9 10.6a1.6 1.6 0 0 0 0 2.3l2.1 2.6"/><line x1="8.3" y1="6.2" x2="12.4" y2="10.3"/></svg>`))
	svgMenuTrash     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 5.8h12"/><path d="M7.5 5.8V4.2a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1v1.6"/><path d="M5.6 5.8l.8 10.1a1.2 1.2 0 0 0 1.2 1.1h4.8a1.2 1.2 0 0 0 1.2-1.1l.8-10.1"/></svg>`))

	menuIconPin       = mustMenuIcon(svgMenuPin)
	menuIconUnread    = mustMenuIcon(svgMenuUnread)
	menuIconCheck     = mustMenuIcon(svgMenuCheck)
	menuIconBell      = mustMenuIcon(svgMenuBell)
	menuIconBellOff   = mustMenuIcon(svgMenuBellOff)
	menuIconArchive   = mustMenuIcon(svgArchiveBox)
	menuIconUnarchive = mustMenuIcon(svgUnarchiveBox)
	menuIconInfo      = mustMenuIcon(svgChatInfo)
	menuIconClear     = mustMenuIcon(svgMenuClear)
	menuIconTrash     = mustMenuIcon(svgMenuTrash)
)

func mustMenuIcon(svg *ui.SVG) ui.MenuIcon {
	ic, err := mygo.NewMenuIconSVG(svg, true)
	if err != nil {
		return nil
	}
	return ic
}

func searchPlaceholderLabel() string {
	if runtime.GOOS == "darwin" {
		return "搜索 (⌘K)"
	}
	return "搜索 (Ctrl+K)"
}

type folderTabEntry struct {
	Index int
	ID    int
	Title string
	IsAll bool
}

// dialogSidebar renders a macOS Telegram-inspired frosted translucent sidebar with
// pill search bar, flat underline folder tabs with unread badges, Archived Chats entry & view,
// right-click context menus, inset rounded dialog rows, and bottom account dock.
func dialogSidebar(mgr *app.AccountManager) {
	vibrant := ui.Current().Vibrancy()

	folderEntries := ui.NewMemoFunc(func() []folderTabEntry {
		filters := mgr.State.DialogFilters.Get()
		if len(filters) == 0 {
			filters = domain.DefaultDialogFilters()
		}
		out := make([]folderTabEntry, len(filters))
		for i, f := range filters {
			out[i] = folderTabEntry{
				Index: i,
				ID:    f.ID,
				Title: f.Title,
				IsAll: f.IsDefaultAll,
			}
		}
		return out
	}, nil)

	archivedDialogs := ui.NewMemoFunc(func() []domain.Dialog {
		all := mgr.State.Dialogs.Get()
		var out []domain.Dialog
		for _, d := range all {
			if d.IsArchived() {
				out = append(out, d)
			}
		}
		return out
	}, nil)

	filtered := ui.NewMemoFunc(func() []domain.Dialog {
		all := mgr.State.Dialogs.Get()
		query := strings.ToLower(strings.TrimSpace(mgr.State.SearchQuery.Get()))
		viewingArchive := mgr.State.ViewingArchive.Get()
		filters := mgr.State.DialogFilters.Get()
		activeFilter := app.ActiveDialogFilter(filters, mgr.State.FolderIndex.Get())

		out := make([]domain.Dialog, 0, len(all))
		for _, d := range all {
			if viewingArchive {
				if !d.IsArchived() {
					continue
				}
			} else if query == "" {
				if !activeFilter.Matches(d) {
					continue
				}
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

	showArchiveBanner := ui.NewMemo(func() bool {
		if mgr.State.ViewingArchive.Get() {
			return false
		}
		if strings.TrimSpace(mgr.State.SearchQuery.Get()) != "" {
			return false
		}
		if len(archivedDialogs.Get()) == 0 {
			return false
		}
		activeFilter := app.ActiveDialogFilter(mgr.State.DialogFilters.Get(), mgr.State.FolderIndex.Get())
		return activeFilter.IsDefaultAll
	})

	activeProfile := ui.NewMemo(func() domain.AccountProfile {
		id := mgr.State.ActiveAccountID.Get()
		for _, a := range mgr.State.Accounts.Get() {
			if a.ID == id {
				return a
			}
		}
		return domain.AccountProfile{FirstName: "TelegramGO"}
	})

	activeAccountName := ui.NewMemo(func() string {
		return activeProfile.Get().DisplayName()
	})

	isQueryTGLink := ui.NewMemo(func() bool {
		return domain.IsTGLink(mgr.State.SearchQuery.Get())
	})

	filteredContacts := ui.NewMemoFunc(func() []domain.Contact {
		all := mgr.State.Contacts.Get()
		query := strings.ToLower(strings.TrimSpace(mgr.State.ContactSearchQuery.Get()))
		if query == "" {
			return all
		}
		out := make([]domain.Contact, 0, len(all))
		for _, c := range all {
			haystack := strings.ToLower(c.DisplayName() + " " + c.Username + " " + c.Phone + " " + domain.FormatPhoneNumber(c.Phone))
			if strings.Contains(haystack, query) {
				out = append(out, c)
			}
		}
		return out
	}, nil)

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

			// Switchable sidebar body (Contacts / Chats / Account Profile) with floating capsule dock hovering above the bottom bar.
			ui.Box().Style(s.Of(
				s.Width(s.Fill),
				s.Grow(1),
				s.MinHeight(0),
				s.Overflow(s.Clip),
			)).Children(func() {
				ui.DynamicOn(mgr.State.SidebarTab.Get, func(tab domain.SidebarTab) {
					switch tab {
					case domain.SidebarTabContacts:
						sidebarContactsView(mgr, filteredContacts)
					case domain.SidebarTabProfile:
						sidebarProfileView(mgr, activeProfile)
					default:
						sidebarChatsView(mgr, folderEntries, archivedDialogs, filtered, showArchiveBanner, isQueryTGLink)
					}
				})

				// Apple Liquid Glass floating navigation pill hovering directly above the bottom account switcher bar.
				sidebarFloatingDock(mgr, activeProfile)
			})

			// Bottom frosted account switcher bar (aligned 62 DIP height with right composer bar).
			accountBottomBar(mgr)
		})
}

func sidebarChatsView(
	mgr *app.AccountManager,
	folderEntries *ui.Memo[[]folderTabEntry],
	archivedDialogs *ui.Memo[[]domain.Dialog],
	filtered *ui.Memo[[]domain.Dialog],
	showArchiveBanner *ui.Memo[bool],
	isQueryTGLink *ui.Memo[bool],
) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		// macOS Telegram pill search bar + TG short-link quick-open pill + flat underline folder tabs (or Archive header).
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.NoShrink(true),
			s.BorderColor(colorGlassHairline),
			s.BorderWidth(s.Pad(0, 0, 1, 0)),
		)).Children(func() {
			sidebarSearchPill(mgr)

			ui.Show(isQueryTGLink, func() {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(0, 12, 8, 12))).Children(func() {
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
			})

			ui.Show(mgr.State.ViewingArchive, func() {
				archiveHeaderBar(mgr, archivedDialogs)
			}, func() {
				sidebarFolderTabs(mgr, folderEntries)
			})
		})

		// Optional pinned "已归档聊天" entry row at the top of "所有聊天" when archived dialogs exist.
		ui.Show(showArchiveBanner, func() {
			archivedFolderEntryRow(mgr, archivedDialogs)
		})

		// Virtualized dialog list with macOS inset rounded selection pills & right-click context menus.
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
			Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 76, 0)))
	})
}

// sidebarSearchPill renders the macOS Telegram full-pill rounded search box with centered
// magnifying glass + shortcut hint when idle, switching smoothly to left icon + clear button when active.
func sidebarSearchPill(mgr *app.AccountManager) {
	searchFocused := ui.NewSignal(false)
	var searchInput *ui.TextInputElement

	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if searchInput != nil {
			searchInput.Focus()
		}
	})

	ui.Box().Style(s.Of(
		s.Width(s.Fill),
		s.Padding(2, 12, 8, 12),
		s.NoShrink(true),
	)).Children(func() {
		ui.Box().
			Label("会话搜索栏").
			Style(s.Of(
				s.Width(s.Fill),
				s.Height(36),
				s.Radius(18),
				s.Background(colorSearchPillBg),
				s.BorderColor(colorSearchPillBorder),
				s.BorderWidth(1),
				s.Overflow(s.Clip),
				s.FocusWithin(s.BorderColor(colorComposerFocusBorder)),
			)).
			Children(func() {
				searchInput = ui.TextInputBase(mgr.State.SearchQuery).
					OnSubmit(func() {
						q := strings.TrimSpace(mgr.State.SearchQuery.Peek())
						if q != "" && mgr.OpenTGLink(q) {
							mgr.State.SearchQuery.Set("")
						}
					})
				searchInput.
					Label("搜索会话").
					OnFocus(func(focused bool) {
						searchFocused.Set(focused)
					}).
					OnKey(func(k ui.KeyEvent) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 && mgr.State.SearchQuery.Peek() != "" {
							mgr.State.SearchQuery.Set("")
							return true
						}
						return false
					}).
					Style(s.Of(
						s.Width(s.Fill),
						s.Height(s.Fill),
						s.Padding(8, 30, 8, 34),
						s.Cursor(s.CursorText),
						s.FontSize(13),
						s.Background(s.Transparent),
						s.TextColor(colorBubbleText),
						s.CaretColor(colorBrand),
					))

				// Centered icon + "搜索 (⌘K)/(Ctrl+K)" overlay when unfocused and empty (matches macOS Telegram).
				ui.Show(func() bool {
					return !searchFocused.Get() && mgr.State.SearchQuery.Get() == ""
				}, func() {
					ui.Row().
						Style(s.Of(
							s.Position(s.Absolute),
							s.Top(0),
							s.Right(0),
							s.Bottom(0),
							s.Left(0),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Gap(6),
							s.Cursor(s.CursorText),
						)).
						OnClick(func() {
							if searchInput != nil {
								searchInput.Focus()
							}
						}).
						Children(func() {
							ui.Icon(svgSidebarSearch).Style(s.Of(
								s.Size(15, 15),
								s.TextColor(colorSearchPillIcon),
								s.NoShrink(true),
							))
							ui.Text(searchPlaceholderLabel()).Style(s.Of(
								s.FontSize(13),
								s.TextColor(colorSearchPillPlaceholder),
								s.SingleLine(true),
							))
						})
				}, func() {
					// Left-aligned magnifier icon while focused or typing.
					ui.Box().Style(s.Of(
						s.Position(s.Absolute),
						s.Left(12),
						s.Top(0),
						s.Bottom(0),
						s.Align(s.Center),
						s.Justify(s.Center),
					)).Children(func() {
						ui.Icon(svgSidebarSearch).Style(s.Of(
							s.Size(15, 15),
							s.TextColor(colorSearchPillIcon),
						))
					})

					// Right-aligned clear × pill when text is non-empty.
					ui.Show(func() bool {
						return mgr.State.SearchQuery.Get() != ""
					}, func() {
						ui.Box().Style(s.Of(
							s.Position(s.Absolute),
							s.Right(9),
							s.Top(0),
							s.Bottom(0),
							s.Align(s.Center),
							s.Justify(s.Center),
						)).Children(func() {
							ui.ButtonBase().
								Label("清除搜索").
								Style(s.Of(
									s.Size(18, 18),
									s.Radius(9),
									s.Background(colorTabBadgeMutedBg),
									s.Align(s.Center),
									s.Justify(s.Center),
									s.TextColor(s.Hex("#FFFFFF")),
									s.Hover(s.Background(colorTabInactive)),
								)).
								OnClick(func() {
									mgr.State.SearchQuery.Set("")
									if searchInput != nil {
										searchInput.Focus()
									}
								}).
								Children(func() {
									ui.Text("×").Style(s.Of(
										s.FontSize(12),
										s.FontWeight(s.Bold),
										s.TextColor(s.Hex("#FFFFFF")),
									))
								})
						})
					})
				})
			})
	})
}

// sidebarFolderTabs renders flat macOS Telegram folder tabs with unread count badges and a blue bottom underline.
func sidebarFolderTabs(mgr *app.AccountManager, entries *ui.Memo[[]folderTabEntry]) {
	ui.Row().
		Role(ui.RoleTabList).
		Label("会话分组栏").
		Scrollbars(false).
		Style(s.Of(
			s.Width(s.Fill),
			s.NoShrink(true),
			s.Padding(0, 14),
			s.Gap(18),
			s.Align(s.End),
			s.Overflow(s.Scroll),
		)).
		Children(func() {
			ui.For(entries, func(e folderTabEntry) int {
				return e.ID
			}, func(entry folderTabEntry) {
				idx := entry.Index
				title := entry.Title
				isAll := entry.IsAll

				ui.ButtonBase().
					Role(ui.RoleTab).
					Label("分组 " + title).
					Style(s.Of(
						s.NoShrink(true),
						s.Direction(s.Vertical),
						s.Align(s.Stretch),
						s.Gap(0),
						s.Padding(0),
						s.Cursor(s.CursorPointer),
					)).
					OnClick(func() {
						mgr.SelectFolder(idx)
					}).
					Children(func() {
						ui.Row().Style(s.Of(
							s.MinHeight(22),
							s.Padding(4, 0, 8, 0),
							s.Align(s.Center),
							s.Gap(5),
							s.NoShrink(true),
						)).Children(func() {
							ui.Text(title).Style(s.Of(
								s.FontSize(13.5),
								s.SingleLine(true),
								s.NoShrink(true),
								s.Dynamic(func() s.Attr {
									if mgr.State.FolderIndex.Get() == idx {
										return s.Of(
											s.FontWeight(s.Semibold),
											s.TextColor(colorBubbleText),
										)
									}
									return s.Of(
										s.FontWeight(s.Medium),
										s.TextColor(colorTabInactive),
										s.Hover(s.TextColor(colorBubbleText)),
									)
								}),
							))

							if !isAll {
								ui.Show(func() bool {
									filters := mgr.State.DialogFilters.Get()
									if idx < 0 || idx >= len(filters) {
										return false
									}
									n, _ := filters[idx].UnreadSummary(mgr.State.Dialogs.Get())
									return n > 0
								}, func() {
									ui.Box().Style(s.Of(
										s.NoShrink(true),
										s.MinWidth(20),
										s.Height(19),
										s.PaddingX(6),
										s.Radius(9.5),
										s.Align(s.Center),
										s.Justify(s.Center),
										s.Dynamic(func() s.Attr {
											filters := mgr.State.DialogFilters.Get()
											if idx >= 0 && idx < len(filters) {
												_, hasUnmuted := filters[idx].UnreadSummary(mgr.State.Dialogs.Get())
												if !hasUnmuted {
													return s.Background(colorTabBadgeMutedBg)
												}
											}
											return s.Background(colorTabBadgeBg)
										}),
									)).Children(func() {
										ui.Text(func() string {
											filters := mgr.State.DialogFilters.Get()
											if idx < 0 || idx >= len(filters) {
												return ""
											}
											n, _ := filters[idx].UnreadSummary(mgr.State.Dialogs.Get())
											if n > 99 {
												return "99+"
											}
											return fmt.Sprintf("%d", n)
										}).Style(s.Of(
											s.FontSize(11),
											s.FontWeight(s.Semibold),
											s.TextColor(s.Hex("#FFFFFF")),
										))
									})
								})
							}
						})

						// Active blue rounded bottom underline bar (flush above divider).
						ui.Box().Style(s.Of(
							s.Width(s.Fill),
							s.Height(3),
							s.Radius(1.5),
							s.Dynamic(func() s.Attr {
								if mgr.State.FolderIndex.Get() == idx {
									return s.Background(colorTabBadgeBg)
								}
								return s.Background(s.Transparent)
							}),
						))
					})
			})
		})
}

// archiveHeaderBar renders the navigation header when browsing Archived Chats.
func archiveHeaderBar(mgr *app.AccountManager, archived *ui.Memo[[]domain.Dialog]) {
	ui.Row().
		Label("已归档聊天顶栏").
		Style(s.Of(
			s.Width(s.Fill),
			s.NoShrink(true),
			s.Padding(2, 12, 8, 10),
			s.Align(s.Center),
			s.Gap(8),
		)).
		Children(func() {
			ui.ButtonBase().
				Label("退出归档列表").
				Tooltip("返回所有聊天").
				Style(s.Of(
					s.Padding(4, 9, 4, 6),
					s.Radius(8),
					s.Align(s.Center),
					s.Gap(3),
					s.TextColor(colorBrand),
					s.Hover(s.Background(colorRowHover)),
				)).
				OnClick(func() {
					mgr.SetViewingArchive(false)
				}).
				Children(func() {
					ui.Icon(svgBackArrow).Style(s.Size(15, 15))
					ui.Text("返回").Style(s.Of(
						s.FontSize(13),
						s.FontWeight(s.Semibold),
						s.TextColor(colorBrand),
					))
				})

			ui.Text("已归档聊天").Style(s.Of(
				s.Grow(1),
				s.FontSize(13.5),
				s.FontWeight(s.Semibold),
				s.TextColor(colorBubbleText),
				s.SingleLine(true),
			))

			ui.Box().Style(s.Of(
				s.Padding(2, 7),
				s.Radius(9),
				s.Background(colorTabBadgeMutedBg),
				s.Align(s.Center),
				s.Justify(s.Center),
			)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("%d", len(archived.Get()))
				}).Style(s.Of(
					s.FontSize(11),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Hex("#FFFFFF")),
				))
			})
		})
}

// archivedFolderEntryRow renders the macOS Telegram "已归档聊天" folder entry card at the top of the main dialog list.
func archivedFolderEntryRow(mgr *app.AccountManager, archived *ui.Memo[[]domain.Dialog]) {
	ui.Box().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(66),
			s.NoShrink(true),
			s.Padding(4, 8, 2, 8),
		)).
		Children(func() {
			ui.Row().
				Label("已归档聊天入口").
				Style(s.Of(
					s.Width(s.Fill),
					s.Height(60),
					s.PaddingX(10),
					s.Radius(12),
					s.Align(s.Center),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colorRowHover)),
				)).
				OnClick(func() {
					mgr.SetViewingArchive(true)
				}).
				PopoverMenu(func(m *ui.Menu) {
					styleContextMenu(m)
					m.Item("打开已归档聊天").Icon(menuIconArchive).OnClick(func() {
						mgr.SetViewingArchive(true)
					})
					hasUnread := false
					for _, d := range archived.Peek() {
						if d.IsUnread() {
							hasUnread = true
							break
						}
					}
					m.Item("全部标记为已读").Icon(menuIconCheck).Disabled(!hasUnread).OnClick(func() {
						mgr.MarkAllArchivedRead()
					})
				}).
				Children(func() {
					// Circular archive icon badge matching 44×44 dialog avatars.
					ui.Box().Style(s.Of(
						s.Size(44, 44),
						s.NoShrink(true),
						s.Radius(22),
						s.Background(colorArchiveAvatarBg),
						s.BorderColor(s.LightDark(s.RGBA(255, 255, 255, 0.72), s.RGBA(255, 255, 255, 0.14))),
						s.BorderWidth(1),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(s.Hex("#FFFFFF")),
					)).Children(func() {
						ui.Icon(svgArchiveBox).Style(s.Size(21, 21))
					})

					ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3))).Children(func() {
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
							ui.Text("已归档聊天").Style(s.Of(
								s.Grow(1),
								s.FontSize(14),
								s.FontWeight(s.Semibold),
								s.TextColor(colorBubbleText),
								s.SingleLine(true),
							))
							ui.Text(func() string {
								return fmt.Sprintf("%d 个会话", len(archived.Get()))
							}).Style(s.Of(
								s.NoShrink(true),
								s.FontSize(11),
								s.TextColor(colorBubbleMuted),
							))
						})

						ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
							ui.Text(func() string {
								list := archived.Get()
								names := make([]string, 0, min(len(list), 4))
								for i := 0; i < len(list) && i < 4; i++ {
									names = append(names, list[i].Title)
								}
								return strings.Join(names, ", ")
							}).Style(s.Of(
								s.Grow(1),
								s.MinWidth(0),
								s.FontSize(12),
								s.TextColor(colorBubbleMuted),
								s.SingleLine(true),
								s.Ellipsis("…"),
							))

							ui.Show(func() bool {
								for _, d := range archived.Get() {
									if d.IsUnread() {
										return true
									}
								}
								return false
							}, func() {
								ui.Box().Style(s.Of(
									s.NoShrink(true),
									s.MinWidth(20),
									s.Height(19),
									s.PaddingX(6),
									s.Radius(9.5),
									s.Align(s.Center),
									s.Justify(s.Center),
									s.Dynamic(func() s.Attr {
										for _, d := range archived.Get() {
											if d.IsUnread() && !d.IsMuted {
												return s.Background(colorTabBadgeBg)
											}
										}
										return s.Background(colorTabBadgeMutedBg)
									}),
								)).Children(func() {
									ui.Text(func() string {
										n := 0
										for _, d := range archived.Get() {
											if d.IsUnread() {
												n++
											}
										}
										return fmt.Sprintf("%d", n)
									}).Style(s.Of(
										s.FontSize(11),
										s.FontWeight(s.Semibold),
										s.TextColor(s.Hex("#FFFFFF")),
									))
								})
							})
						})
					})
				})
		})
}

func styleContextMenu(m *ui.Menu) {
	m.MaxWidth(220).
		Style(
			s.Padding(6),
			s.Radius(12),
			s.MinWidth(176),
			s.Background(colorContextMenuBg),
			s.BorderWidth(1),
			s.BorderColor(colorContextMenuBorder),
			shadowFloatingPanel,
		).
		ItemStyle(
			s.Padding(6, 10),
			s.MinHeight(30),
			s.Radius(7),
			s.FontSize(13),
		).
		SeparatorStyle(
			s.Margin(4, 8),
			s.Background(colorGlassHairline),
		)
}

func buildDialogContextMenu(mgr *app.AccountManager, fallback domain.Dialog, m *ui.Menu) {
	styleContextMenu(m)

	// Look up the freshest dialog snapshot so repeated right-clicks always reflect latest state.
	d := fallback
	for _, cur := range mgr.State.Dialogs.Peek() {
		if cur.Peer == fallback.Peer {
			d = cur
			break
		}
	}
	peer := d.Peer

	if d.IsPinned {
		m.Item("取消置顶").Icon(menuIconPin).OnClick(func() {
			mgr.ToggleDialogPin(peer)
		})
	} else {
		m.Item("置顶会话").Icon(menuIconPin).OnClick(func() {
			mgr.ToggleDialogPin(peer)
		})
	}

	if d.IsUnread() {
		m.Item("标记为已读").Icon(menuIconCheck).OnClick(func() {
			mgr.ToggleDialogUnread(peer)
		})
	} else {
		m.Item("标记为未读").Icon(menuIconUnread).OnClick(func() {
			mgr.ToggleDialogUnread(peer)
		})
	}

	if d.IsMuted {
		m.Item("开启通知").Icon(menuIconBell).OnClick(func() {
			mgr.ToggleDialogMute(peer)
		})
	} else {
		m.Item("关闭通知").Icon(menuIconBellOff).OnClick(func() {
			mgr.ToggleDialogMute(peer)
		})
	}

	if d.IsArchived() {
		m.Item("移出归档").Icon(menuIconUnarchive).OnClick(func() {
			mgr.SetDialogArchived(peer, false)
		})
	} else {
		m.Item("归档会话").Icon(menuIconArchive).OnClick(func() {
			mgr.SetDialogArchived(peer, true)
		})
	}

	m.Separator()

	m.Item("查看会话详情").Icon(menuIconInfo).OnClick(func() {
		mgr.OpenDialogInfo(peer)
	})
	m.Item("清空聊天记录").Icon(menuIconClear).OnClick(func() {
		mgr.ClearDialogHistory(peer)
	})

	m.Separator()

	deleteLabel := "删除会话"
	switch d.Peer.Type {
	case domain.PeerChat:
		deleteLabel = "退出群组"
	case domain.PeerChannel:
		deleteLabel = "退出频道"
	}
	m.Item(deleteLabel).Icon(menuIconTrash).Danger().OnClick(func() {
		mgr.DeleteOrLeaveDialog(peer)
	})
}

func dialogRow(mgr *app.AccountManager, d domain.Dialog, r ui.ListRow) {
	preview := d.LastMessageText
	if d.Draft != "" {
		preview = "[草稿] " + d.Draft
	} else if d.LastMessageSender != "" && d.Peer.Type == domain.PeerChat {
		preview = d.LastMessageSender + ": " + preview
	}

	// Attach right-click & keyboard context menu directly to the virtualized list row element.
	r.Element().PopoverMenu(func(m *ui.Menu) {
		buildDialogContextMenu(mgr, d, m)
	})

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
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(5))).Children(func() {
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
							if d.IsMuted {
								ui.Icon(svgMenuBellOff).Style(s.Of(
									s.Size(12, 12),
									s.NoShrink(true),
									s.Dynamic(func() s.Attr {
										if r.Selected() {
											return s.TextColor(colorRowSelectedMuted)
										}
										return s.TextColor(colorBubbleMuted)
									}),
								))
							}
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
							if d.IsArchived() && !mgr.State.ViewingArchive.Get() {
								ui.Text("已归档").Style(s.Of(
									s.NoShrink(true),
									s.FontSize(9),
									s.FontWeight(s.Semibold),
									s.Padding(1, 5),
									s.Radius(5),
									s.Background(colorRowHover),
									s.TextColor(colorBubbleMuted),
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
								badgeBg := colorTabBadgeBg
								if d.IsMuted {
									badgeBg = colorTabBadgeMutedBg
								}
								ui.Box().Style(s.Of(
									s.NoShrink(true),
									s.MinWidth(20),
									s.Height(19),
									s.PaddingX(6),
									s.Radius(10),
									s.Background(badgeBg),
									s.Align(s.Center),
									s.Justify(s.Center),
								)).Children(func() {
									ui.Text(fmt.Sprintf("%d", d.UnreadCount)).Style(s.Of(
										s.FontSize(11),
										s.FontWeight(s.Semibold),
										s.TextColor(s.Hex("#FFFFFF")),
									))
								})
							} else if d.UnreadMark {
								dotBg := colorTabBadgeBg
								if d.IsMuted {
									dotBg = colorTabBadgeMutedBg
								}
								ui.Box().
									Label("未读标记").
									Style(s.Of(
										s.NoShrink(true),
										s.Size(10, 10),
										s.Radius(5),
										s.Background(dotBg),
									))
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
