package tgview

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	// Bold circular contact silhouette matching the macOS Telegram floating dock reference.
	svgDockContacts = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none"><circle cx="12" cy="12" r="9.5" stroke="currentColor" stroke-width="2.4"/><circle cx="12" cy="9.1" r="3.2" fill="currentColor"/><path d="M6.1 18.3C7.3 15.5 9.45 14.1 12 14.1s4.7 1.4 5.9 4.2a9.5 9.5 0 0 1-11.8 0z" fill="currentColor"/></svg>`))

	// Overlapping filled double chat bubbles matching the macOS Telegram floating dock reference.
	svgDockChats = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M9.6 3.8C5.25 3.8 1.8 6.85 1.8 10.6c0 1.72.73 3.3 1.94 4.5l-1.06 3.16a.52.52 0 0 0 .68.66l3.48-1.34c.86.25 1.8.38 2.76.38 4.35 0 7.8-3.05 7.8-6.8S13.95 3.8 9.6 3.8z"/><path d="M18.45 8.1c.15.66.23 1.35.23 2.06 0 4.55-3.95 8.26-8.95 8.48 1.24 1.15 3 1.86 4.95 1.86.88 0 1.72-.14 2.5-.39l3.08 1.22a.48.48 0 0 0 .64-.6l-.9-2.88c1.25-1.08 2.04-2.55 2.04-4.2 0-2.58-1.52-4.7-3.59-5.55z" opacity="0.92"/></svg>`))

	svgRefreshIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M14.5 9a5.5 5.5 0 1 1-1.45-3.72"/><polyline points="14.6 3.2 14.6 6.2 11.6 6.2"/></svg>`))
	svgCameraEdit  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 6.2a1.6 1.6 0 0 1 1.6-1.6h1.3l1-1.4h5.2l1 1.4h1.3a1.6 1.6 0 0 1 1.6 1.6v6.8a1.6 1.6 0 0 1-1.6 1.6H4.1a1.6 1.6 0 0 1-1.6-1.6V6.2z"/><circle cx="9" cy="9.5" r="2.5"/></svg>`))

	colorFloatingDockBg       = s.LightDark(s.RGBA(255, 255, 255, 0.80), s.RGBA(24, 32, 42, 0.86))
	colorFloatingDockBorder   = s.LightDark(s.RGBA(255, 255, 255, 0.92), s.RGBA(255, 255, 255, 0.14))
	colorFloatingDockActiveBg = s.LightDark(s.RGBA(15, 23, 42, 0.085), s.RGBA(255, 255, 255, 0.14))
	colorFloatingDockHoverBg  = s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(255, 255, 255, 0.07))
	colorFloatingDockIconIdle = s.LightDark(s.Hex("#334155"), s.Hex("#F1F5F9"))
	colorFloatingDockIconAct  = s.LightDark(s.Hex("#007AFF"), s.Hex("#2AABEE"))

	glassMatFloatingDock = glass.Glass{
		Style:   glass.Regular,
		Clarity: 0.14,
	}
)

// pickProfileAvatarFile opens an OS image picker and uploads the chosen photo as the active account's avatar.
var pickProfileAvatarFile = func(mgr *app.AccountManager) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "选择新头像图片（JPG / PNG）",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mgr.UploadSelfAvatar(paths[0])
	}()
}

// sidebarFloatingDock renders the Apple Liquid Glass capsule floating directly above
// the bottom account switcher bar, providing 3 navigation tabs:
//   - Left:   联系人列表 (Contacts)
//   - Center: 会话列表 (Chats)
//   - Right:  账号设置 (Account Profile Editor, showing the active account's circular avatar)
func sidebarFloatingDock(mgr *app.AccountManager, activeProfile *ui.Memo[domain.AccountProfile]) {
	dock := ui.Row().
		Label("侧边栏悬浮导航").
		Material(glassMatFloatingDock).
		Style(s.Of(
			s.Position(s.Absolute),
			s.Left(14),
			s.Right(14),
			s.Bottom(14),
			s.Height(52),
			s.Radius(26),
			s.Padding(5, 6),
			s.Align(s.Center),
			s.Gap(4),
			s.BorderColor(colorFloatingDockBorder),
			s.BorderWidth(1),
			shadowFloatingPanel,
		)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, colorFloatingDockBg, 26)
		})

	dock.Children(func() {
		// Left button: Contacts list.
		floatingDockTabButton(
			mgr,
			domain.SidebarTabContacts,
			"联系人",
			"联系人列表",
			func(active bool) {
				color := colorFloatingDockIconIdle
				if active {
					color = colorFloatingDockIconAct
				}
				ui.Icon(svgDockContacts).Style(s.Of(
					s.Size(23, 23),
					s.TextColor(color),
				))
			},
		)

		// Center button: Chats list (default active tab).
		floatingDockTabButton(
			mgr,
			domain.SidebarTabChats,
			"会话",
			"会话列表",
			func(active bool) {
				color := colorFloatingDockIconIdle
				if active {
					color = colorFloatingDockIconAct
				}
				ui.Icon(svgDockChats).Style(s.Of(
					s.Size(25, 25),
					s.TextColor(color),
				))
			},
		)

		// Right button: Account settings & profile editor (renders active account avatar like the reference dock).
		floatingDockTabButton(
			mgr,
			domain.SidebarTabProfile,
			"账号设置",
			"账号设置与个人资料",
			func(active bool) {
				ringColor := s.Transparent
				if active {
					ringColor = colorFloatingDockIconAct
				}
				ui.Box().Style(s.Of(
					s.Width(32),
					s.Height(32),
					s.Radius(16),
					s.Padding(2),
					s.BorderColor(ringColor),
					s.BorderWidth(2),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).Children(func() {
					ui.Dynamic(func() {
						accountAvatar(mgr, activeProfile.Get(), 26, 10)
					})
				})
			},
		)
	})
}

func floatingDockTabButton(
	mgr *app.AccountManager,
	tab domain.SidebarTab,
	label string,
	tooltip string,
	content func(active bool),
) {
	ui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Style(s.Of(
			s.Grow(1),
			s.Height(42),
			s.Radius(21),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if mgr.State.SidebarTab.Get() == tab {
					return s.Background(colorFloatingDockActiveBg)
				}
				return s.Of(
					s.Background(s.Transparent),
					s.Hover(s.Background(colorFloatingDockHoverBg)),
				)
			}),
		)).
		OnClick(func() {
			mgr.SetSidebarTab(tab)
		}).
		Children(func() {
			ui.DynamicOn(func() bool {
				return mgr.State.SidebarTab.Get() == tab
			}, content)
		})
}

// sidebarContactsView renders the searchable Contacts book with real avatars, online indicators,
// and one-click jump into direct conversations.
func sidebarContactsView(mgr *app.AccountManager, filteredContacts *ui.Memo[[]domain.Contact]) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		// Contact search bar + manual refresh button.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.NoShrink(true),
			s.BorderColor(colorGlassHairline),
			s.BorderWidth(s.Pad(0, 0, 1, 0)),
		)).Children(func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(8, 12, 8, 12),
				s.Align(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.Box().
					Label("联系人搜索栏").
					Style(s.Of(
						s.Grow(1),
						s.MinWidth(0),
						s.Height(36),
						s.Radius(18),
						s.Background(colorSearchPillBg),
						s.BorderColor(colorSearchPillBorder),
						s.BorderWidth(1),
						s.Overflow(s.Clip),
						s.FocusWithin(s.BorderColor(colorComposerFocusBorder)),
					)).
					Children(func() {
						var contactInput *ui.TextInputElement
						contactInput = ui.TextInputBase(mgr.State.ContactSearchQuery)
						contactInput.
							Label("搜索联系人").
							Style(s.Of(
								s.Width(s.Fill),
								s.Height(s.Fill),
								s.Padding(8, 28, 8, 34),
								s.Cursor(s.CursorText),
								s.FontSize(13),
								s.Background(s.Transparent),
								s.TextColor(colorBubbleText),
								s.CaretColor(colorBrand),
							))

						ui.Box().
							HitTest(func(float32, float32, ui.Rect) bool { return false }).
							Style(s.Of(
								s.Position(s.Absolute),
								s.Left(12),
								s.Top(0),
								s.Bottom(0),
								s.Align(s.Center),
								s.Justify(s.Center),
							)).
							Children(func() {
								ui.Icon(svgSidebarSearch).Style(s.Of(
									s.Size(15, 15),
									s.TextColor(colorSearchPillIcon),
								))
							})

						ui.Show(func() bool {
							return mgr.State.ContactSearchQuery.Get() == ""
						}, func() {
							ui.Row().
								HitTest(func(float32, float32, ui.Rect) bool { return false }).
								Style(s.Of(
									s.Position(s.Absolute),
									s.Left(34),
									s.Right(12),
									s.Top(0),
									s.Bottom(0),
									s.Align(s.Center),
								)).
								Children(func() {
									ui.Text("搜索联系人").Style(s.Of(
										s.FontSize(13),
										s.TextColor(colorSearchPillPlaceholder),
										s.SingleLine(true),
									))
								})
						})

						ui.Show(func() bool {
							return mgr.State.ContactSearchQuery.Get() != ""
						}, func() {
							ui.Box().Style(s.Of(
								s.Position(s.Absolute),
								s.Right(8),
								s.Top(0),
								s.Bottom(0),
								s.Align(s.Center),
								s.Justify(s.Center),
							)).Children(func() {
								ui.ButtonBase().
									Label("清空联系人搜索").
									Style(s.Of(
										s.Size(18, 18),
										s.Radius(9),
										s.Background(s.LightDark(s.RGBA(15, 23, 42, 0.14), s.RGBA(255, 255, 255, 0.18))),
										s.TextColor(s.LightDark(s.Hex("#FFFFFF"), s.Hex("#E2E8F0"))),
										s.Align(s.Center),
										s.Justify(s.Center),
									)).
									OnClick(func() {
										mgr.State.ContactSearchQuery.Set("")
									}).
									Children(func() {
										ui.Icon(svgWindowClose).Style(s.Size(8, 8))
									})
							})
						})
					})

				ui.ButtonBase().
					Label("刷新联系人").
					Tooltip("刷新联系人列表").
					Disabled(mgr.State.ContactsLoading).
					Style(s.Of(
						s.Size(34, 34),
						s.NoShrink(true),
						s.Radius(17),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(s.Palette.TextMuted),
						s.Hover(s.Of(
							s.Background(colorRowHover),
							s.TextColor(colorBubbleText),
						)),
					)).
					OnClick(func() {
						mgr.LoadContacts(true)
					}).
					Children(func() {
						ui.Icon(svgRefreshIcon).Style(s.Size(16, 16))
					})
			})

			// Compact contacts count & loading status strip.
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(0, 14, 8, 14),
				s.Align(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.Text(func() string {
					if mgr.State.ContactsLoading.Get() {
						return "正在同步联系人…"
					}
					n := len(filteredContacts.Get())
					return fmt.Sprintf("联系人（%d）", n)
				}).Style(s.Of(
					s.FontSize(11.5),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.TextMuted),
					s.Grow(1),
				))
			})
		})

		// Error banner with quick retry if contact loading fails.
		ui.Show(func() bool {
			return mgr.State.ContactsError.Get() != ""
		}, func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(8, 12),
				s.Background(colorDangerBg),
				s.Align(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.Text(mgr.State.ContactsError).Style(s.Of(
					s.FontSize(11.5),
					s.TextColor(s.Palette.Danger),
					s.Grow(1),
				))
				ui.Button("重试").OnClick(func() {
					mgr.LoadContacts(true)
				})
			})
		})

		// Empty state when no contacts match.
		ui.Show(func() bool {
			return !mgr.State.ContactsLoading.Get() && len(filteredContacts.Get()) == 0
		}, func() {
			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Grow(1),
				s.Padding(32, 20, 90, 20),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(8),
			)).Children(func() {
				ui.Text(func() string {
					if strings.TrimSpace(mgr.State.ContactSearchQuery.Get()) != "" {
						return "未找到匹配的联系人"
					}
					return "暂无联系人"
				}).Style(s.Of(
					s.FontSize(13),
					s.TextColor(s.Palette.TextMuted),
				))
			})
		}, func() {
			ui.List(filteredContacts, func(c domain.Contact) int64 {
				return c.UserID
			}, func(c domain.Contact, _ ui.ListRow) {
				contactRow(mgr, c)
			}).
				RowHeight(60).
				Label("联系人列表").
				RowLabel(func(c domain.Contact) string { return c.DisplayName() }).
				Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 76, 0)))
		})
	})
}

func contactRow(mgr *app.AccountManager, c domain.Contact) {
	sub := c.StatusText
	if sub == "" {
		if c.Username != "" {
			sub = "@" + c.Username
		} else if c.Phone != "" {
			sub = domain.FormatPhoneNumber(c.Phone)
		} else {
			sub = "离线"
		}
	}
	subColor := s.Palette.TextMuted
	if c.IsOnline {
		subColor = colorOnline
	}

	dlgAvatar := domain.Dialog{
		Peer:            c.PeerKey(),
		Title:           c.DisplayName(),
		AvatarColor:     c.AvatarColor,
		AvatarLocalPath: c.AvatarLocalPath,
		IsOnline:        c.IsOnline,
	}

	ui.Box().Style(s.Of(
		s.Width(s.Fill),
		s.Height(60),
		s.Padding(2, 8),
	)).Children(func() {
		ui.ButtonBase().
			Label("联系人 " + c.DisplayName()).
			Tooltip("点击与 " + c.DisplayName() + " 开始聊天").
			Style(s.Of(
				s.Width(s.Fill),
				s.Height(56),
				s.PaddingX(10),
				s.Radius(12),
				s.Align(s.Center),
				s.Gap(10),
				s.Cursor(s.CursorPointer),
				s.Dynamic(func() s.Attr {
					if mgr.State.ActivePeer.Get() == c.PeerKey() {
						return s.Of(
							s.Background(colorRowSelected),
							s.BorderColor(colorRowSelectedRing),
							s.BorderWidth(1),
						)
					}
					return s.Hover(s.Background(colorRowHover))
				}),
			)).
			OnClick(func() {
				mgr.OpenContactChat(c)
			}).
			Children(func() {
				peerAvatar(mgr, dlgAvatar, 40, 14, true)

				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
					ui.Text(c.DisplayName()).Style(s.Of(
						s.FontSize(13.5),
						s.FontWeight(s.Semibold),
						s.TextColor(colorBubbleText),
						s.SingleLine(true),
						s.Ellipsis("…"),
					))
					ui.Text(sub).Style(s.Of(
						s.FontSize(11.5),
						s.TextColor(subColor),
						s.SingleLine(true),
						s.Ellipsis("…"),
					))
				})
			})
	})
}

// sidebarProfileView renders the Account Settings & Self Profile Editor tab (right button on the floating dock).
func sidebarProfileView(mgr *app.AccountManager, activeProfile *ui.Memo[domain.AccountProfile]) {
	ui.Column().Style(s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Scroll),
		s.Padding(10, 12, 84, 12),
		s.Gap(12),
	)).Children(func() {
		// Profile hero card: large circular avatar + change photo button + display name + phone/@username.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(16, 14),
			s.Radius(14),
			s.Background(colorGroupedCardBg),
			s.BorderColor(colorGroupedCardBorder),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Gap(8),
		)).Children(func() {
			ui.Dynamic(func() {
				accountAvatar(mgr, activeProfile.Get(), 68, 24)
			})

			ui.Text(func() string {
				return activeProfile.Get().DisplayName()
			}).Style(s.Of(
				s.FontSize(15.5),
				s.FontWeight(s.Bold),
				s.TextColor(colorBubbleText),
				s.SingleLine(true),
				s.Ellipsis("…"),
			))

			ui.Text(func() string {
				p := activeProfile.Get()
				parts := make([]string, 0, 2)
				if phone := formatAccountPhone(p.Phone); phone != "" {
					parts = append(parts, phone)
				}
				if u := strings.TrimSpace(p.Username); u != "" {
					parts = append(parts, "@"+u)
				}
				if len(parts) == 0 {
					return connectionLabel(p.Connection)
				}
				return strings.Join(parts, " · ")
			}).Style(s.Of(
				s.FontSize(11.5),
				s.TextColor(s.Palette.TextMuted),
				s.SingleLine(true),
				s.Ellipsis("…"),
			))

			ui.ButtonBase().
				Label("更换头像").
				Tooltip("选择本地图片上传为当前账号头像").
				Disabled(mgr.State.ProfileSaving).
				Style(s.Of(
					s.Padding(5, 12),
					s.Radius(14),
					s.Background(colorInfoBannerBg),
					s.BorderColor(colorRowSelectedRing),
					s.BorderWidth(1),
					s.TextColor(colorBrand),
					s.Align(s.Center),
					s.Gap(5),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colorRowSelected)),
				)).
				OnClick(func() {
					pickProfileAvatarFile(mgr)
				}).
				Children(func() {
					ui.Icon(svgCameraEdit).Style(s.Size(14, 14))
					ui.Text("更换头像").Style(s.Of(
						s.FontSize(12),
						s.FontWeight(s.Semibold),
					))
				})
		})

		// Editable profile details card.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(14, 12),
			s.Radius(14),
			s.Background(colorGroupedCardBg),
			s.BorderColor(colorGroupedCardBorder),
			s.BorderWidth(1),
			s.Gap(10),
		)).Children(func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
				ui.Text("编辑个人资料").Style(s.Of(
					s.FontSize(13),
					s.FontWeight(s.Semibold),
					s.TextColor(colorBubbleText),
					s.Grow(1),
				))
				ui.Show(mgr.State.ProfileLoading, func() {
					ui.Text("同步中…").Style(s.Of(
						s.FontSize(11),
						s.TextColor(s.Palette.TextMuted),
					))
				})
			})

			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
				ui.Text("名字").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				ui.TextInput(mgr.State.ProfileFirstName).
					Placeholder("输入名字（必填）").
					Label("编辑名字").
					Style(s.Width(s.Fill))
			})

			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
				ui.Text("姓氏").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				ui.TextInput(mgr.State.ProfileLastName).
					Placeholder("输入姓氏（可选）").
					Label("编辑姓氏").
					Style(s.Width(s.Fill))
			})

			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
				ui.Text("用户名（@username）").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				ui.TextInput(mgr.State.ProfileUsername).
					Placeholder("例如 alex_dev（5-32 位字母/数字/下划线）").
					Label("编辑用户名").
					Style(s.Width(s.Fill))
			})

			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
				ui.Text("个人简介").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				ui.TextInput(mgr.State.ProfileBio).
					Placeholder("介绍一下自己（最多 70 字）").
					Label("编辑个人简介").
					Style(s.Width(s.Fill))
			})

			ui.Show(func() bool {
				return mgr.State.ProfileError.Get() != ""
			}, func() {
				ui.Text(mgr.State.ProfileError).Style(s.Of(
					s.FontSize(11.5),
					s.TextColor(s.Palette.Danger),
				))
			})

			ui.Show(func() bool {
				return mgr.State.ProfileNotice.Get() != ""
			}, func() {
				ui.Text(mgr.State.ProfileNotice).Style(s.Of(
					s.FontSize(11.5),
					s.TextColor(colorOnline),
				))
			})

			ui.PrimaryButton(func() string {
				if mgr.State.ProfileSaving.Get() {
					return "保存中…"
				}
				return "保存个人资料"
			}).
				Label("保存个人资料").
				Disabled(mgr.State.ProfileSaving).
				Style(s.Width(s.Fill)).
				OnClick(func() {
					mgr.SaveSelfProfile()
				})
		})

		// Quick actions card linking to app-wide settings and multi-account addition.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(6),
			s.Radius(14),
			s.Background(colorGroupedCardBg),
			s.BorderColor(colorGroupedCardBorder),
			s.BorderWidth(1),
			s.Gap(4),
		)).Children(func() {
			ui.ButtonBase().
				Label("打开应用与代理设置").
				Style(s.Of(
					s.Width(s.Fill),
					s.Height(36),
					s.PaddingX(10),
					s.Radius(9),
					s.Align(s.Center),
					s.Gap(8),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colorRowHover)),
				)).
				OnClick(func() {
					mgr.State.SettingsMessage.Set("")
					mgr.State.ShowSettings.Set(true)
				}).
				Children(func() {
					ui.Icon(svgSettingsGear).Style(s.Of(s.Size(16, 16), s.TextColor(s.Palette.TextMuted)))
					ui.Text("外观、代理与存储设置…").Style(s.Of(
						s.FontSize(12.5),
						s.TextColor(colorBubbleText),
						s.Grow(1),
					))
				})

			ui.ButtonBase().
				Label("在账号设置中添加新账号").
				Style(s.Of(
					s.Width(s.Fill),
					s.Height(36),
					s.PaddingX(10),
					s.Radius(9),
					s.Align(s.Center),
					s.Gap(8),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colorRowHover)),
				)).
				OnClick(func() {
					mgr.OpenAddAccountModal()
				}).
				Children(func() {
					ui.Icon(svgUserPlus).Style(s.Of(s.Size(16, 16), s.TextColor(colorBrand)))
					ui.Text("添加新账号…").Style(s.Of(
						s.FontSize(12.5),
						s.FontWeight(s.Semibold),
						s.TextColor(colorBrand),
						s.Grow(1),
					))
				})
		})
	})
}
