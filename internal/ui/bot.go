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
	svgBotMenu      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><line x1="3.5" y1="5.5" x2="16.5" y2="5.5"/><line x1="3.5" y1="10" x2="16.5" y2="10"/><line x1="3.5" y1="14.5" x2="12.5" y2="14.5"/></svg>`))
	svgBotKeyboard  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 22 22" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="4.5" width="17" height="13" rx="2.5"/><rect x="5.5" y="7.5" width="2" height="2" rx="0.4" fill="currentColor" stroke="none"/><rect x="10" y="7.5" width="2" height="2" rx="0.4" fill="currentColor" stroke="none"/><rect x="14.5" y="7.5" width="2" height="2" rx="0.4" fill="currentColor" stroke="none"/><line x1="6.5" y1="13.5" x2="15.5" y2="13.5"/></svg>`))
	svgExternalLink = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 3.5h6v6"/><line x1="12.5" y1="3.5" x2="6" y2="10"/><path d="M10.5 10.5v2a1 1 0 0 1-1 1h-6a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1h2"/></svg>`))
	svgCopySmall    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="5.5" y="5.5" width="7.5" height="7.5" rx="1.4"/><path d="M10.5 5.5V3.8a1 1 0 0 0-1-1H3.8a1 1 0 0 0-1 1v5.7a1 1 0 0 0 1 1h1.7"/></svg>`))
	svgLinkChain    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M8.5 11.5l3-3"/><path d="M7.2 14.5l-1.7 1.7a3 3 0 0 1-4.2-4.2l1.7-1.7"/><path d="M12.8 5.5l1.7-1.7a3 3 0 0 1 4.2 4.2l-1.7 1.7"/></svg>`))
)

var (
	colorInlineBtnBg      = s.LightDark(s.RGBA(255, 255, 255, 0.68), s.RGBA(28, 39, 54, 0.68))
	colorInlineBtnHover   = s.LightDark(s.RGBA(255, 255, 255, 0.88), s.RGBA(42, 56, 76, 0.86))
	colorInlineBtnBorder  = s.LightDark(s.RGBA(255, 255, 255, 0.82), s.RGBA(255, 255, 255, 0.13))
	colorInlinePrimaryBg  = s.LightDark(s.RGBA(0, 122, 255, 0.14), s.RGBA(10, 132, 255, 0.26))
	colorInlineSuccessBg  = s.LightDark(s.RGBA(52, 199, 89, 0.16), s.RGBA(48, 209, 88, 0.26))
	colorInlineDangerBg   = s.LightDark(s.RGBA(255, 59, 48, 0.14), s.RGBA(255, 69, 58, 0.26))
	colorInlinePrimaryTxt = s.LightDark(s.Hex("#0066D6"), s.Hex("#E0F2FE"))
	colorInlineSuccessTxt = s.LightDark(s.Hex("#15803D"), s.Hex("#DCFCE7"))
	colorInlineDangerTxt  = s.LightDark(s.Hex("#C81E1E"), s.Hex("#FFE4E6"))
	colorHighlightRing    = s.LightDark(s.Hex("#007AFF"), s.Hex("#0A84FF"))
)

func openExternalURLSafely(rawURL string) {
	if strings.TrimSpace(rawURL) == "" {
		return
	}
	_ = mygo.Shell.OpenExternal(rawURL)
}

// botMenuButtonAndPopover renders Telegram's bot "菜单" Liquid Glass pill beside the composer attach button
// with an upward Liquid Glass Popover listing all slash commands and optional Mini App webview entry.
func botMenuButtonAndPopover(mgr *app.AccountManager) {
	hasBotMenu := ui.NewMemo(func() bool {
		bi := mgr.State.ActiveBotInfo.Get()
		if bi == nil {
			return false
		}
		if len(bi.Commands) > 0 {
			return true
		}
		return bi.MenuButton != nil && bi.MenuButton.Kind == domain.BotMenuWebView && bi.MenuButton.URL != ""
	})

	ui.Show(hasBotMenu, func() {
		menuOpen := ui.NewSignal(false)
		searchQuery := ui.NewSignal("")
		var anchor ui.Element

		ui.Watch(mgr.State.ActivePeer.Get, func(_, _ domain.PeerKey) {
			menuOpen.Set(false)
		})

		ui.ButtonBase().
			Ref(&anchor).
			Label("机器人菜单").
			Tooltip("打开机器人指令菜单").
			Material(glassMatAccentBtn).
			Style(s.Of(
				s.Height(42),
				s.NoShrink(true),
				s.Radius(21),
				s.PaddingX(13),
				s.BorderColor(s.RGBA(255, 255, 255, 0.28)),
				s.BorderWidth(1),
				s.TextColor(s.Hex("#FFFFFF")),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(5),
				shadowGlassControl,
				s.Hover(s.Background(colorBrandHover)),
			)).
			OnClick(func() {
				searchQuery.Set("")
				menuOpen.Set(!menuOpen.Peek())
			}).
			Children(func() {
				ui.Icon(svgBotMenu).Style(s.Size(16, 16))
				ui.Text("菜单").Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
			})

		ui.Popover(anchor, menuOpen, func(panel ui.Element) {
			panel.
				Material(glassMatPopover).
				Style(s.Of(
					s.Width(332),
					s.MaxHeight(364),
					s.BorderColor(colorPopoverBorder),
					s.BorderWidth(1),
					s.Radius(16),
					shadowFloatingPanel,
					s.Padding(10),
					s.Gap(8),
				))

			ui.Dynamic(func() {
				bi := mgr.State.ActiveBotInfo.Get()
				if bi == nil {
					return
				}

				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.PaddingX(4))).Children(func() {
					ui.Text("机器人指令菜单").Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
					if bi.Username != "" {
						ui.Text("@" + bi.Username).Style(s.Of(s.FontSize(11), s.TextColor(colorBrand)))
					}
				})

				// Optional Bot Mini App launcher button (BotMenuButtonWebView).
				if bi.MenuButton != nil && bi.MenuButton.Kind == domain.BotMenuWebView && bi.MenuButton.URL != "" {
					label := bi.MenuButton.Text
					if label == "" {
						label = "打开机器人应用"
					}
					webURL := bi.MenuButton.URL
					ui.ButtonBase().
						Label("机器人网页应用 " + label).
						Style(s.Of(
							s.Width(s.Fill),
							s.Padding(8, 12),
							s.Radius(10),
							s.Background(colorInlinePrimaryBg),
							s.BorderColor(colorRowSelectedRing),
							s.BorderWidth(1),
							s.TextColor(colorInlinePrimaryTxt),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Hover(s.Background(colorPopoverSelected)),
						)).
						OnClick(func() {
							menuOpen.Set(false)
							if !mgr.OpenTGLink(webURL) {
								openExternalURLSafely(webURL)
							}
						}).
						Children(func() {
							ui.Text(label).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold)))
							ui.Icon(svgExternalLink).Style(s.Size(14, 14))
						})
				}

				if len(bi.Commands) > 5 {
					ui.SearchField(searchQuery).
						Placeholder("筛选 /指令…").
						Label("筛选机器人指令").
						Style(s.Of(s.Width(s.Fill), s.Radius(10)))
				}

				ui.Column().Style(s.Of(
					s.Width(s.Fill),
					s.MaxHeight(240),
					s.Overflow(s.Scroll),
					s.Gap(2),
				)).Children(func() {
					ui.Dynamic(func() {
						q := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(searchQuery.Get()), "/"))
						matched := 0
						for _, item := range bi.Commands {
							cmd := item
							if q != "" &&
								!strings.Contains(strings.ToLower(cmd.Command), q) &&
								!strings.Contains(strings.ToLower(cmd.Description), q) {
								continue
							}
							matched++
							ui.ButtonBase().
								Label("机器人命令 /" + cmd.Command).
								Style(s.Of(
									s.Width(s.Fill),
									s.Padding(7, 10),
									s.Radius(9),
									s.Align(s.Center),
									s.Gap(10),
									s.Hover(s.Background(colorPopoverRowHover)),
								)).
								OnClick(func() {
									menuOpen.Set(false)
									mgr.SendBotCommand(cmd.Command)
								}).
								Children(func() {
									ui.Text("/" + cmd.Command).Style(s.Of(
										s.FontSize(13),
										s.FontWeight(s.Semibold),
										s.TextColor(colorBrand),
										s.NoShrink(true),
									))
									ui.Text(cmd.Description).Style(s.Of(
										s.Grow(1),
										s.MinWidth(0),
										s.FontSize(12),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									))
								})
						}
						if matched == 0 {
							ui.Text("没有匹配的机器人命令").Style(s.Of(
								s.Padding(12),
								s.FontSize(12),
								s.TextColor(s.Palette.TextMuted),
							))
						}
					})
				})
			})
		}, ui.Placement{
			Side:   ui.SideTop,
			Align:  s.Start,
			Offset: 10,
		})
	})
}

// slashCommandSuggestionsBar displays inline frosted slash-command autocomplete above the composer when typing "/...".
func slashCommandSuggestionsBar(mgr *app.AccountManager) {
	matchingCommands := ui.NewMemoFunc(func() []domain.BotCommand {
		bi := mgr.State.ActiveBotInfo.Get()
		if bi == nil || len(bi.Commands) == 0 {
			return nil
		}
		draft := mgr.State.Draft.Get()
		if !strings.HasPrefix(draft, "/") || strings.Contains(draft, " ") {
			return nil
		}
		prefix := strings.ToLower(strings.TrimPrefix(draft, "/"))
		out := make([]domain.BotCommand, 0, len(bi.Commands))
		for _, cmd := range bi.Commands {
			if prefix == "" || strings.HasPrefix(strings.ToLower(cmd.Command), prefix) {
				out = append(out, cmd)
			}
			if len(out) >= 6 {
				break
			}
		}
		return out
	}, nil)

	ui.Show(func() bool {
		return len(matchingCommands.Get()) > 0
	}, func() {
		bar := ui.Column().
			Label("指令自动补全栏").
			Style(s.Of(
				s.Width(s.Fill),
				s.BorderColor(colorGlassHairline),
				s.BorderWidth(s.Pad(1, 0, 0, 0)),
				s.Padding(6, 14),
				s.Gap(2),
			))
		applyFrostedSurface(bar, glassBlurPanel, colorSubBarBg, 0, true).
			Children(func() {
				ui.Dynamic(func() {
					for _, item := range matchingCommands.Get() {
						cmd := item
						ui.ButtonBase().
							Label("补全命令 /" + cmd.Command).
							Style(s.Of(
								s.Width(s.Fill),
								s.Padding(5, 8),
								s.Radius(8),
								s.Align(s.Center),
								s.Gap(10),
								s.Hover(s.Background(colorRowHover)),
							)).
							OnClick(func() {
								mgr.SendBotCommand(cmd.Command)
							}).
							Children(func() {
								ui.Text("/" + cmd.Command).Style(s.Of(
									s.FontSize(13),
									s.FontWeight(s.Semibold),
									s.TextColor(colorBrand),
									s.NoShrink(true),
								))
								ui.Text(cmd.Description).Style(s.Of(
									s.Grow(1),
									s.MinWidth(0),
									s.FontSize(12),
									s.TextColor(s.Palette.TextMuted),
									s.SingleLine(true),
									s.Ellipsis("…"),
								))
							})
					}
				})
			})
	})
}

// botReplyKeyboardPanel renders the active bot's custom frosted ReplyKeyboardMarkup right above the composer bar
// (keeping the 62-DIP composer bar strictly bottom-aligned with the left bottom account switcher bar).
func botReplyKeyboardPanel(mgr *app.AccountManager) {
	visible := ui.NewMemo(func() bool {
		kb := mgr.State.ReplyKeyboard.Get()
		return kb != nil && len(kb.Rows) > 0 && mgr.State.ShowReplyKeyboard.Get()
	})

	ui.Show(visible, func() {
		panel := ui.Column().
			Label("机器人回复键盘").
			Style(s.Of(
				s.Width(s.Fill),
				s.BorderColor(colorGlassHairline),
				s.BorderWidth(s.Pad(1, 0, 0, 0)),
				s.Padding(8, 14),
				s.Gap(6),
			))
		applyFrostedSurface(panel, glassBlurPanel, colorSubBarBg, 0, true).
			Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))).Children(func() {
					ui.Text("机器人快捷键盘").Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted)))
					ui.ButtonBase().
						Label("收起回复键盘").
						Style(s.Of(s.Padding(2, 8), s.Radius(7), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(colorRowHover)))).
						OnClick(func() {
							mgr.ToggleReplyKeyboard()
						}).
						Children(func() {
							ui.Text("收起").Style(s.FontSize(11))
						})
				})

				ui.Dynamic(func() {
					kb := mgr.State.ReplyKeyboard.Get()
					if kb == nil {
						return
					}
					for _, row := range kb.Rows {
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
							for _, item := range row {
								btn := item
								bg, txt := botButtonColors(btn.Style)
								ui.ButtonBase().
									Label("回复键盘 " + btn.Text).
									Style(s.Of(
										s.Grow(1),
										s.MinWidth(0),
										s.Height(36),
										s.Radius(11),
										s.PaddingX(10),
										s.Background(bg),
										s.BorderColor(colorInlineBtnBorder),
										s.BorderWidth(1),
										s.TextColor(txt),
										s.Align(s.Center),
										s.Justify(s.Center),
										s.Gap(5),
										shadowBubble,
										s.Hover(s.Background(colorInlineBtnHover)),
									)).
									OnClick(func() {
										mgr.PressReplyKeyboardButton(btn, openExternalURLSafely)
									}).
									Children(func() {
										ui.Text(btn.Text).Style(s.Of(
											s.FontSize(13),
											s.FontWeight(s.Medium),
											s.SingleLine(true),
											s.Ellipsis("…"),
										))
										if btn.Kind == domain.BtnWebView {
											ui.Icon(svgExternalLink).Style(s.Size(12, 12))
										}
									})
							}
						})
					}
				})
			})
	})
}

// inlineKeyboardMarkup renders a message's ReplyInlineMarkup rows as frosted macOS Telegram glass tiles beneath the bubble.
func inlineKeyboardMarkup(mgr *app.AccountManager, msg domain.Message) {
	if msg.ReplyMarkup == nil || msg.ReplyMarkup.Kind != domain.MarkupInline || len(msg.ReplyMarkup.Rows) == 0 {
		return
	}
	c := ui.Current()
	ui.Column().
		Label(fmt.Sprintf("内联按钮 #%d", msg.ID)).
		Style(s.Of(
			s.Width(s.Fill),
			s.MaxWidth(540),
			s.Gap(5),
			s.Margin(5, 0, 0, 0),
		)).
		Children(func() {
			for _, row := range msg.ReplyMarkup.Rows {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(5))).Children(func() {
					for _, item := range row {
						btn := item
						bg, border, txt, mat := botInlineButtonTheme(btn.Style)
						ui.ButtonBase().
							Label("内联按钮 " + btn.Text).
							Tooltip(inlineButtonTooltip(btn)).
							Disabled(btn.Kind == domain.BtnDisabled).
							Material(mat).
							Style(s.Of(
								s.Grow(1),
								s.MinWidth(0),
								s.Height(35),
								s.Radius(12),
								s.PaddingX(10),
								s.Background(bg),
								s.BorderColor(border),
								s.BorderWidth(1),
								s.TextColor(txt),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Gap(5),
								shadowBubble,
								s.Hover(s.Background(colorInlineBtnHover)),
							)).
							OnClick(func() {
								mgr.PressInlineButton(msg, btn, openExternalURLSafely, func(text string) {
									c.WriteClipboard(text)
								})
							}).
							Children(func() {
								ui.Text(btn.Text).Style(s.Of(
									s.FontSize(12),
									s.FontWeight(s.Semibold),
									s.SingleLine(true),
									s.Ellipsis("…"),
								))
								switch btn.Kind {
								case domain.BtnURL, domain.BtnWebView:
									ui.Icon(svgExternalLink).Style(s.Size(12, 12))
								case domain.BtnCopy:
									ui.Icon(svgCopySmall).Style(s.Size(12, 12))
								}
							})
					}
				})
			}
		})
}

func botInlineButtonTheme(st domain.KeyboardButtonStyle) (bg, border, txt s.Color, mat ui.Material) {
	switch st {
	case domain.BtnStylePrimary:
		return colorInlinePrimaryBg,
			s.LightDark(s.RGBA(0, 122, 255, 0.28), s.RGBA(10, 132, 255, 0.36)),
			colorInlinePrimaryTxt,
			glass.Glass{Style: glass.Regular, Tint: s.LightDark(s.RGBA(0, 122, 255, 0.20), s.RGBA(10, 132, 255, 0.30)), Interactive: true, Clarity: 0.28}
	case domain.BtnStyleSuccess:
		return colorInlineSuccessBg,
			s.LightDark(s.RGBA(52, 199, 89, 0.30), s.RGBA(48, 209, 88, 0.36)),
			colorInlineSuccessTxt,
			glass.Glass{Style: glass.Regular, Tint: s.LightDark(s.RGBA(52, 199, 89, 0.22), s.RGBA(48, 209, 88, 0.30)), Interactive: true, Clarity: 0.28}
	case domain.BtnStyleDanger:
		return colorInlineDangerBg,
			s.LightDark(s.RGBA(255, 59, 48, 0.28), s.RGBA(255, 69, 58, 0.36)),
			colorInlineDangerTxt,
			glass.Glass{Style: glass.Regular, Tint: s.LightDark(s.RGBA(255, 59, 48, 0.20), s.RGBA(255, 69, 58, 0.30)), Interactive: true, Clarity: 0.28}
	default:
		return colorInlineBtnBg, colorInlineBtnBorder, colorBubbleText, glassMatInlineBtn
	}
}

func botButtonColors(st domain.KeyboardButtonStyle) (bg s.Color, txt s.Color) {
	switch st {
	case domain.BtnStylePrimary:
		return colorInlinePrimaryBg, colorInlinePrimaryTxt
	case domain.BtnStyleSuccess:
		return colorInlineSuccessBg, colorInlineSuccessTxt
	case domain.BtnStyleDanger:
		return colorInlineDangerBg, colorInlineDangerTxt
	default:
		return colorInlineBtnBg, colorBubbleText
	}
}

func inlineButtonTooltip(btn domain.KeyboardButton) string {
	switch btn.Kind {
	case domain.BtnURL, domain.BtnWebView:
		if domain.IsTGLink(btn.URL) {
			return "在 TelegramGO 中打开：" + btn.URL
		}
		return "打开链接：" + btn.URL
	case domain.BtnCopy:
		return "点击复制：" + btn.CopyText
	case domain.BtnSwitchInline:
		return "填入内联查询：" + btn.SwitchQuery
	default:
		return btn.Text
	}
}

// invitePreviewDialog renders an Apple Liquid Glass sheet for t.me/+hash and tg://join?invite=hash links.
func invitePreviewDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.InviteModalOpen, func(panel ui.Element) {
		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(420),
				s.Padding(22),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(12),
			))

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))).Children(func() {
			ui.Text("私密会话邀请").Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
			ui.Button("×").Label("关闭邀请弹窗").OnClick(func() {
				mgr.CloseInviteModal()
			})
		})

		ui.Dynamic(func() {
			if mgr.State.InviteLoading.Get() {
				ui.Text("正在解析 Telegram 邀请短链…").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
				return
			}
			if errText := mgr.State.InviteError.Get(); errText != "" {
				ui.Text(errText).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger)))
				return
			}
			info := mgr.State.InviteInfo.Get()
			if info == nil {
				return
			}
			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Padding(12),
				s.Radius(12),
				s.Background(colorGroupedCardBg),
				s.BorderColor(colorGroupedCardBorder),
				s.BorderWidth(1),
				s.Gap(6),
			)).Children(func() {
				ui.Text(info.Title).Style(s.Of(s.FontSize(15), s.FontWeight(s.Semibold)))
				kindLabel := "私密群组"
				if info.IsBroadcast {
					kindLabel = "私密频道"
				} else if info.IsChannel {
					kindLabel = "私密超级群组"
				}
				meta := kindLabel
				if info.ParticipantsCount > 0 {
					meta = fmt.Sprintf("%s · %d 位成员", kindLabel, info.ParticipantsCount)
				}
				ui.Text(meta).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				if info.About != "" {
					ui.Text(info.About).Style(s.Of(s.FontSize(13), s.TextColor(colorBubbleText)))
				}
				if info.RequestNeeded {
					ui.Text("该会话启用了入群审批，点击后将提交申请。").Style(s.Of(s.FontSize(12), s.TextColor(colorSyncing)))
				}
			})
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.End), s.Gap(8))).Children(func() {
			ui.Button("取消").OnClick(func() {
				mgr.CloseInviteModal()
			})
			ui.PrimaryButton("加入会话").
				Label("确认加入邀请会话").
				Disabled(func() bool {
					return mgr.State.InviteLoading.Get() ||
						mgr.State.InviteError.Get() != "" ||
						mgr.State.InviteInfo.Get() == nil
				}).
				OnClick(func() {
					mgr.ConfirmJoinInvite()
				})
		})
	})
}

// botNoticeBanner shows bot callback answers and TG short-link status notices as a frosted strip at the top of the chat pane
// so they never overlap the bottom composer bar or bot menu button.
func botNoticeBanner(mgr *app.AccountManager) {
	visible := ui.NewMemo(func() bool {
		return strings.TrimSpace(mgr.State.BotNotice.Get()) != ""
	})
	ui.Show(visible, func() {
		banner := ui.Row().
			Label("机器人状态提示").
			Style(s.Of(
				s.Width(s.Fill),
				s.BorderColor(colorGlassHairline),
				s.BorderWidth(s.Pad(0, 0, 1, 0)),
				s.Padding(7, 16),
				s.Align(s.Center),
				s.Gap(10),
			))
		applyFrostedSurface(banner, glassBlurPanel, colorInlinePrimaryBg, 0, false).
			Children(func() {
				ui.Text(mgr.State.BotNotice).Style(s.Of(
					s.Grow(1),
					s.MinWidth(0),
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(colorInlinePrimaryTxt),
					s.SingleLine(true),
					s.Ellipsis("…"),
				))
				ui.ButtonBase().
					Label("关闭提示").
					Style(s.Of(
						s.Size(22, 22),
						s.NoShrink(true),
						s.Radius(11),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(colorInlinePrimaryTxt),
						s.Hover(s.Background(colorRowHover)),
					)).
					OnClick(func() {
						mgr.DismissBotNotice()
					}).
					Children(func() {
						ui.Text("×").Style(s.FontSize(13))
					})
			})
	})
}

// botAlertDialog displays alert popups returned by messages.getBotCallbackAnswer(alert=true) in a Liquid Glass sheet.
func botAlertDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.BotAlertOpen, func(panel ui.Element) {
		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(380),
				s.Padding(22),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(12),
			))
		ui.Text("机器人提示").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))
		ui.Text(mgr.State.BotAlertText).Style(s.Of(s.FontSize(13), s.TextColor(colorBubbleText)))
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.End))).Children(func() {
			ui.PrimaryButton("知道了").Label("关闭机器人提示").OnClick(func() {
				mgr.CloseBotAlert()
			})
		})
	})
}
