package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func (m *AccountManager) showNotice(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	var seq int
	done := make(chan struct{})
	m.post(func() {
		seq = m.State.BotNoticeSeq.Peek() + 1
		m.State.BotNotice.Set(text)
		m.State.BotNoticeSeq.Set(seq)
		close(done)
	})
	m.goRun(func() {
		select {
		case <-done:
		case <-m.rootCtx.Done():
			return
		}
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			m.post(func() {
				if m.State.BotNoticeSeq.Peek() == seq {
					m.State.BotNotice.Set("")
				}
			})
		case <-m.rootCtx.Done():
		}
	})
}

// DismissBotNotice immediately clears the top-of-chat bot/link notice banner.
func (m *AccountManager) DismissBotNotice() {
	m.post(func() {
		m.State.BotNotice.Set("")
	})
}

// loadBotInfoAsync queries available bot commands and custom menu button for the selected peer.
func (m *AccountManager) loadBotInfoAsync(id domain.AccountID, peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 12*time.Second)
		defer cancel()
		info, err := b.LoadBotInfo(ctx, peer)
		if err != nil {
			return
		}
		m.mu.Lock()
		stillActive := m.activeID == id
		m.mu.Unlock()
		if !stillActive {
			return
		}
		m.post(func() {
			if m.State.ActivePeer.Peek() == peer {
				m.State.ActiveBotInfo.Set(info)
			}
		})
	})
}

// latestReplyKeyboard scans messages from newest to oldest and returns the effective bottom reply keyboard (or nil if hidden/absent).
func latestReplyKeyboard(msgs []domain.Message) *domain.ReplyMarkup {
	for i := len(msgs) - 1; i >= 0; i-- {
		rm := msgs[i].ReplyMarkup
		if rm == nil || msgs[i].Outgoing {
			continue
		}
		switch rm.Kind {
		case domain.MarkupHide:
			return nil
		case domain.MarkupReply:
			if len(rm.Rows) > 0 {
				cp := *rm
				return &cp
			}
		}
	}
	return nil
}

func (m *AccountManager) syncReplyKeyboard(peer domain.PeerKey, msgs []domain.Message) {
	kb := latestReplyKeyboard(msgs)
	m.post(func() {
		if m.State.ActivePeer.Peek() != peer {
			return
		}
		prev := m.State.ReplyKeyboard.Peek()
		m.State.ReplyKeyboard.Set(kb)
		if kb == nil {
			m.State.ShowReplyKeyboard.Set(false)
		} else if prev == nil {
			m.State.ShowReplyKeyboard.Set(true)
		}
	})
}

// ToggleReplyKeyboard expands or collapses the active bot's custom bottom reply keyboard.
func (m *AccountManager) ToggleReplyKeyboard() {
	m.post(func() {
		if m.State.ReplyKeyboard.Peek() == nil {
			m.State.ShowReplyKeyboard.Set(false)
			return
		}
		m.State.ShowReplyKeyboard.Update(func(v bool) bool { return !v })
	})
}

// SendBotCommand sends a slash command (e.g. "status" or "/status") immediately to the active peer.
func (m *AccountManager) SendBotCommand(cmd string) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return
	}
	if !strings.HasPrefix(cmd, "/") {
		cmd = "/" + cmd
	}
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}
	m.sendTextToPeer(peer, cmd, 0, "")
}

// PressReplyKeyboardButton sends a bottom reply keyboard button's text (or triggers its WebView URL).
func (m *AccountManager) PressReplyKeyboardButton(btn domain.KeyboardButton, onExternalURL func(string)) {
	if btn.Kind == domain.BtnWebView && btn.URL != "" {
		if !m.OpenTGLink(btn.URL) && onExternalURL != nil {
			onExternalURL(btn.URL)
		}
		return
	}
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() || strings.TrimSpace(btn.Text) == "" {
		return
	}
	if kb := m.State.ReplyKeyboard.Peek(); kb != nil && kb.SingleUse {
		m.post(func() {
			m.State.ShowReplyKeyboard.Set(false)
		})
	}
	m.sendTextToPeer(peer, btn.Text, 0, "")
}

// PressInlineButton executes an inline keyboard button on a message:
// callback queries, TG short links, external URLs, copy text, inline queries, or user profile jumps.
func (m *AccountManager) PressInlineButton(msg domain.Message, btn domain.KeyboardButton, onExternalURL func(string), onCopy func(string)) {
	switch btn.Kind {
	case domain.BtnDisabled:
		return

	case domain.BtnCopy:
		if btn.CopyText != "" {
			if onCopy != nil {
				onCopy(btn.CopyText)
			}
			m.showNotice("已复制：" + btn.CopyText)
		}
		return

	case domain.BtnURL, domain.BtnWebView:
		if btn.URL == "" {
			return
		}
		if !m.OpenTGLink(btn.URL) && onExternalURL != nil {
			onExternalURL(btn.URL)
		}
		return

	case domain.BtnSwitchInline:
		var prefix string
		if bi := m.State.ActiveBotInfo.Peek(); bi != nil && bi.Username != "" {
			prefix = "@" + bi.Username + " "
		}
		m.post(func() {
			m.State.Draft.Set(prefix + btn.SwitchQuery)
		})
		return

	case domain.BtnUserProfile:
		if btn.UserID > 0 {
			m.OpenTGLink(fmt.Sprintf("tg://user?id=%d", btn.UserID))
		}
		return

	case domain.BtnBuy:
		m.showNotice("当前客户端暂不支持直接拉起 Telegram 支付按钮")
		return

	case domain.BtnCallback, domain.BtnGame:
		if btn.RequiresPassword {
			m.showNotice("该按钮需要两步验证密码确认，暂不支持自动免密回调")
			return
		}
		peer := msg.Peer
		if peer.IsZero() {
			peer = m.State.ActivePeer.Peek()
		}
		if peer.IsZero() || msg.ID <= 0 {
			return
		}
		m.mu.Lock()
		id := m.activeID
		rt, ok := m.runtimes[id]
		if !ok || rt.Backend == nil {
			m.mu.Unlock()
			return
		}
		b := rt.Backend
		m.mu.Unlock()

		cbTimeout := m.botCallbackTimeout
		if cbTimeout <= 0 {
			cbTimeout = 30 * time.Second
		}
		origMsg, prevLatestID := m.snapshotCallbackBaseline(id, peer, msg)

		isGame := btn.Kind == domain.BtnGame
		rowIdx, colIdx := findInlineButtonCoords(msg.ReplyMarkup, btn)
		btnText := btn.Text
		dataCopy := make([]byte, len(btn.CallbackData))
		copy(dataCopy, btn.CallbackData)

		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, cbTimeout)
			res, err := b.PressInlineCallback(ctx, peer, msg.ID, dataCopy, isGame)
			cancel()

			if err != nil && !isGame && strings.Contains(err.Error(), "DATA_INVALID") {
				// Telegram returns 400 DATA_INVALID when local cached/stale inline keyboard bytes
				// no longer match the message on the server. Fetch the fresh message immediately.
				refreshCtx, refreshCancel := context.WithTimeout(m.rootCtx, min(10*time.Second, max(cbTimeout, time.Second)))
				fresh, ferr := b.GetMessage(refreshCtx, peer, msg.ID)
				refreshCancel()
				if ferr == nil && fresh != nil {
					m.applyRefreshedMessage(id, peer, *fresh)
					if freshBtn, ok := findMatchingCallbackButton(fresh.ReplyMarkup, rowIdx, colIdx, btnText); ok &&
						!freshBtn.RequiresPassword && !bytesEqual(freshBtn.CallbackData, dataCopy) {
						origMsg = cloneMessageForCallbackBaseline(*fresh)
						retryData := make([]byte, len(freshBtn.CallbackData))
						copy(retryData, freshBtn.CallbackData)
						retryCtx, retryCancel := context.WithTimeout(m.rootCtx, cbTimeout)
						res, err = b.PressInlineCallback(retryCtx, peer, msg.ID, retryData, false)
						retryCancel()
					} else {
						m.showNotice("该按钮状态已更新或已失效，已自动刷新最新按钮")
						return
					}
				} else {
					m.loadHistoryAsync(id, peer)
					m.showNotice("该按钮状态已过期，正在刷新最新消息…")
					return
				}
			}

			if err != nil && isBotCallbackTimeoutError(err) {
				// Many Telegram bots handle inline callbacks by editing the message or sending a new reply
				// without calling answerCallbackQuery. Check local cache first, then probe the server.
				if m.botActedInCache(id, peer, origMsg, prevLatestID) {
					m.post(func() {
						if m.State.ActiveAccountID.Peek() == id && m.State.ActivePeer.Peek() == peer && !m.peerHasNewer(peer) {
							m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, nil))
						}
					})
					return
				}
				checkTimeout := min(6*time.Second, max(cbTimeout, 500*time.Millisecond))
				checkCtx, checkCancel := context.WithTimeout(m.rootCtx, checkTimeout)
				fresh, ferr := b.GetMessage(checkCtx, peer, msg.ID)
				if ferr == nil && fresh != nil && messageChangedForCallback(origMsg, *fresh) {
					checkCancel()
					m.applyRefreshedMessage(id, peer, *fresh)
					return
				}
				if ferr == nil {
					hist, herr := b.LoadHistory(checkCtx, peer, 0, 10)
					checkCancel()
					if herr == nil && m.applyBotReplySnapshot(id, peer, prevLatestID, hist) {
						return
					}
					m.showNotice("机器人响应超时，请稍后重试")
					return
				}
				checkCancel()
				if strings.Contains(err.Error(), "BOT_RESPONSE_TIMEOUT") {
					m.showNotice("机器人响应超时，请稍后重试")
					return
				}
				m.showNotice("按钮回调超时，请检查网络连接或代理后重试")
				return
			}

			if err != nil {
				m.showNotice(formatBotCallbackError(err))
				return
			}
			if res == nil {
				return
			}
			if res.Alert && res.Message != "" {
				m.post(func() {
					m.State.BotAlertText.Set(res.Message)
					m.State.BotAlertOpen.Set(true)
				})
			} else if res.Message != "" {
				m.showNotice(res.Message)
			}
			if res.URL != "" {
				if !m.OpenTGLink(res.URL) && onExternalURL != nil {
					m.post(func() {
						onExternalURL(res.URL)
					})
				}
			}
		})
	}
}

func isBotCallbackTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	upper := strings.ToUpper(err.Error())
	return strings.Contains(upper, "BOT_RESPONSE_TIMEOUT") ||
		strings.Contains(upper, "CONTEXT DEADLINE EXCEEDED")
}

func cloneMessageForCallbackBaseline(msg domain.Message) domain.Message {
	cp := msg
	if msg.ReplyMarkup != nil {
		rm := *msg.ReplyMarkup
		if len(msg.ReplyMarkup.Rows) > 0 {
			rm.Rows = make([]domain.KeyboardRow, len(msg.ReplyMarkup.Rows))
			for i, row := range msg.ReplyMarkup.Rows {
				rowCopy := make(domain.KeyboardRow, len(row))
				for j, b := range row {
					btnCopy := b
					if len(b.CallbackData) > 0 {
						btnCopy.CallbackData = append([]byte(nil), b.CallbackData...)
					}
					rowCopy[j] = btnCopy
				}
				rm.Rows[i] = rowCopy
			}
		}
		cp.ReplyMarkup = &rm
	}
	return cp
}

func (m *AccountManager) snapshotCallbackBaseline(id domain.AccountID, peer domain.PeerKey, fallback domain.Message) (domain.Message, int64) {
	orig := cloneMessageForCallbackBaseline(fallback)
	prevLatestID := fallback.ID

	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if ok && rt.Cache != nil {
		msgs := rt.Cache.Messages(peer)
		for _, cm := range msgs {
			if cm.ID > prevLatestID {
				prevLatestID = cm.ID
			}
			if cm.ID == fallback.ID {
				orig = cloneMessageForCallbackBaseline(cm)
			}
		}
	}
	m.mu.Unlock()
	return orig, prevLatestID
}

func (m *AccountManager) botActedInCache(id domain.AccountID, peer domain.PeerKey, orig domain.Message, prevLatestID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		return false
	}
	for _, cm := range rt.Cache.Messages(peer) {
		if cm.ID == orig.ID && messageChangedForCallback(orig, cm) {
			return true
		}
		if !cm.Outgoing && cm.ID > prevLatestID {
			return true
		}
	}
	return false
}

func messageChangedForCallback(before, after domain.Message) bool {
	if before.Text != after.Text {
		return true
	}
	if !before.EditDate.Equal(after.EditDate) {
		return true
	}
	return !replyMarkupEqual(before.ReplyMarkup, after.ReplyMarkup)
}

func replyMarkupEqual(a, b *domain.ReplyMarkup) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Kind != b.Kind || len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Rows {
		if len(a.Rows[i]) != len(b.Rows[i]) {
			return false
		}
		for j := range a.Rows[i] {
			ba, bb := a.Rows[i][j], b.Rows[i][j]
			if ba.Kind != bb.Kind || ba.Text != bb.Text || ba.URL != bb.URL || ba.CopyText != bb.CopyText || !bytesEqual(ba.CallbackData, bb.CallbackData) {
				return false
			}
		}
	}
	return true
}

func (m *AccountManager) applyBotReplySnapshot(id domain.AccountID, peer domain.PeerKey, prevLatestID int64, hist []domain.Message) bool {
	var newer []domain.Message
	for _, hm := range hist {
		if !hm.Outgoing && hm.ID > prevLatestID {
			newer = append(newer, hm)
		}
	}
	if len(newer) == 0 {
		return false
	}

	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return true
	}
	msgs := rt.Cache.Messages(peer)
	for _, nm := range newer {
		msgs = appendUniqueMessage(msgs, nm)
	}
	_ = rt.Cache.SaveMessages(peer, msgs)
	dialogs := m.syncDialogTopLocked(rt, peer, msgs)
	isActive := m.activeID == id
	m.mu.Unlock()

	if isActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id {
				return
			}
			if dialogs != nil {
				m.State.Dialogs.Set(dialogs)
			}
			if m.State.ActivePeer.Peek() == peer && !m.peerHasNewer(peer) {
				m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, msgs))
			}
		})
		m.syncReplyKeyboard(peer, msgs)
	}
	return true
}

func findInlineButtonCoords(rm *domain.ReplyMarkup, target domain.KeyboardButton) (int, int) {
	if rm == nil {
		return -1, -1
	}
	for rIdx, row := range rm.Rows {
		for cIdx, b := range row {
			if b.Kind == target.Kind && b.Text == target.Text && bytesEqual(b.CallbackData, target.CallbackData) {
				return rIdx, cIdx
			}
		}
	}
	return -1, -1
}

func findMatchingCallbackButton(rm *domain.ReplyMarkup, rowIdx, colIdx int, text string) (domain.KeyboardButton, bool) {
	if rm == nil || rm.Kind != domain.MarkupInline {
		return domain.KeyboardButton{}, false
	}
	if rowIdx >= 0 && rowIdx < len(rm.Rows) && colIdx >= 0 && colIdx < len(rm.Rows[rowIdx]) {
		cand := rm.Rows[rowIdx][colIdx]
		if cand.Kind == domain.BtnCallback && cand.Text == text {
			return cand, true
		}
	}
	var matched domain.KeyboardButton
	matches := 0
	for _, row := range rm.Rows {
		for _, cand := range row {
			if cand.Kind == domain.BtnCallback && cand.Text == text {
				matched = cand
				matches++
			}
		}
	}
	if matches == 1 {
		return matched, true
	}
	return domain.KeyboardButton{}, false
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func formatBotCallbackError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	upper := strings.ToUpper(msg)
	switch {
	case errors.Is(err, context.DeadlineExceeded),
		strings.Contains(upper, "CONTEXT DEADLINE EXCEEDED"),
		strings.Contains(upper, "BOT_RESPONSE_TIMEOUT"):
		return "机器人响应超时，请稍后重试"
	case strings.Contains(upper, "QUERY_ID_INVALID"):
		return "按钮回调已过期，请重新点击"
	case strings.Contains(upper, "DATA_INVALID"):
		return "按钮状态已更新或已失效，请重新点击刷新后的按钮"
	case strings.Contains(upper, "MESSAGE_ID_INVALID"), strings.Contains(upper, "MSG_ID_INVALID"):
		return "该消息不存在或已被删除"
	case strings.Contains(upper, "PASSWORD_MISSING"), strings.Contains(upper, "SESSION_PASSWORD_NEEDED"):
		return "该按钮需要两步验证密码确认"
	case strings.Contains(upper, "USER_IS_BLOCKED"), strings.Contains(upper, "CHAT_WRITE_FORBIDDEN"):
		return "无法向该机器人发送回调，请检查会话权限"
	case strings.Contains(upper, "EOF"),
		strings.Contains(upper, "CONNECTION RESET"),
		strings.Contains(msg, "MTProto"):
		return "MTProto 连接已断开，正在重连，请稍后重试"
	default:
		return "按钮回调失败：" + msg
	}
}

func (m *AccountManager) applyRefreshedMessage(id domain.AccountID, peer domain.PeerKey, fresh domain.Message) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	msgs := rt.Cache.Messages(peer)
	updated := false
	for i := range msgs {
		if msgs[i].ID == fresh.ID {
			merged := preserveCachedMedia(msgs[i], fresh)
			msgs[i].Text = merged.Text
			msgs[i].Entities = merged.Entities
			msgs[i].EditDate = merged.EditDate
			msgs[i].ReplyMarkup = merged.ReplyMarkup
			msgs[i].Media = merged.Media
			updated = true
			break
		}
	}
	if updated {
		_ = rt.Cache.SaveMessages(peer, msgs)
	}
	dialogs := m.syncDialogTopLocked(rt, peer, msgs)
	isActive := m.activeID == id
	m.mu.Unlock()

	if isActive && updated {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id {
				return
			}
			if dialogs != nil {
				m.State.Dialogs.Set(dialogs)
			}
			if m.State.ActivePeer.Peek() == peer {
				m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, msgs))
			}
		})
		m.syncReplyKeyboard(peer, msgs)
	}
}

// StartActiveBot sends /start (or messages.startBot) to the currently open bot conversation.
func (m *AccountManager) StartActiveBot(startParam string) {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	if strings.TrimSpace(startParam) == "" {
		m.sendTextToPeer(peer, "/start", 0, "")
		return
	}
	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		if err := b.StartBot(ctx, peer, startParam); err != nil {
			m.showNotice("启动机器人失败：" + err.Error())
			return
		}
		m.loadHistoryAsync(id, peer)
		m.loadBotInfoAsync(id, peer)
	})
}

// OpenTGLink parses and handles any tg://, t.me/, telegram.me/, or @username short link in-app.
// Returns true if raw was recognized as a Telegram link and handled (or queued until connected).
func (m *AccountManager) OpenTGLink(raw string) bool {
	link, ok := domain.ParseTGLink(raw)
	if !ok {
		return false
	}

	m.mu.Lock()
	id := m.activeID
	rt, hasRT := m.runtimes[id]
	if !hasRT || rt.Backend == nil {
		// Queue deep links passed at process launch until the active account boots.
		m.pendingTGLink = raw
		m.mu.Unlock()
		return true
	}
	b := rt.Backend
	cachedDialogs := rt.Cache.Dialogs()
	m.mu.Unlock()

	switch link.Kind {
	case domain.TGLinkShare:
		parts := make([]string, 0, 2)
		if link.URL != "" {
			parts = append(parts, link.URL)
		}
		if link.Text != "" {
			parts = append(parts, link.Text)
		}
		shared := strings.TrimSpace(strings.Join(parts, " "))
		if shared != "" {
			m.post(func() {
				m.State.Draft.Set(shared)
			})
			m.showNotice("已将分享链接内容填入输入框")
		}
		return true

	case domain.TGLinkProxy:
		if link.Proxy != nil {
			p := *link.Proxy
			m.post(func() {
				m.State.ProxyTypeInput.Set(string(domain.ProxySOCKS5))
				m.State.ProxyHostInput.Set(p.Host)
				m.State.ProxyPortInput.Set(strconv.Itoa(p.Port))
				m.State.ProxyUserInput.Set(p.Username)
				m.State.ProxyPassInput.Set(p.Password)
				m.State.SettingsMessage.Set(fmt.Sprintf("已从短链预填 SOCKS5 代理 %s:%d，点击保存生效", p.Host, p.Port))
				m.State.ShowSettings.Set(true)
			})
		}
		return true

	case domain.TGLinkPhone:
		for _, d := range cachedDialogs {
			if strings.EqualFold(strings.ReplaceAll(d.Title, " ", ""), strings.ReplaceAll(link.Phone, " ", "")) {
				m.openPeerWithTarget(id, d.Peer, 0, link.Text, "")
				return true
			}
		}
		if link.Text != "" {
			m.post(func() { m.State.Draft.Set(link.Text) })
		}
		m.showNotice("已识别手机号短链：" + link.Phone)
		return true

	case domain.TGLinkPrivatePost:
		targetPeer := domain.PeerKey{Type: domain.PeerChannel, ID: link.ChannelID}
		for _, d := range cachedDialogs {
			if d.Peer.ID == link.ChannelID && (d.Peer.Type == domain.PeerChannel || d.Peer.Type == domain.PeerChat) {
				targetPeer = d.Peer
				break
			}
		}
		m.openPeerWithTarget(id, targetPeer, link.PostID, "", "")
		return true

	case domain.TGLinkUserID:
		targetPeer := domain.PeerKey{Type: domain.PeerUser, ID: link.UserID}
		m.openPeerWithTarget(id, targetPeer, link.PostID, "", "")
		return true

	case domain.TGLinkResolve:
		// Fast-path: check already-synced dialogs for matching @username.
		for _, d := range cachedDialogs {
			if strings.EqualFold(d.Username, link.Username) {
				m.openPeerWithTarget(id, d.Peer, link.PostID, link.Text, link.StartParam)
				return true
			}
		}
		m.showNotice("正在解析 @" + link.Username + "…")
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			dlg, err := b.ResolveUsername(ctx, link.Username)
			if err != nil || dlg == nil {
				errMsg := "未找到对应会话"
				if err != nil {
					errMsg = err.Error()
				}
				m.showNotice(fmt.Sprintf("解析 @%s 失败：%s", link.Username, errMsg))
				return
			}
			m.DismissBotNotice()
			m.upsertDialog(id, *dlg)
			m.openPeerWithTarget(id, dlg.Peer, link.PostID, link.Text, link.StartParam)
		})
		return true

	case domain.TGLinkJoinInvite:
		m.post(func() {
			m.State.InviteInfo.Set(&domain.ChatInviteInfo{Hash: link.InviteHash})
			m.State.InviteError.Set("")
			m.State.InviteLoading.Set(true)
			m.State.InviteModalOpen.Set(true)
		})
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			info, err := b.CheckChatInvite(ctx, link.InviteHash)
			if err != nil {
				m.post(func() {
					m.State.InviteLoading.Set(false)
					m.State.InviteError.Set("邀请链接无效或已过期：" + err.Error())
				})
				return
			}
			if info != nil && info.AlreadyJoined && info.Dialog != nil {
				m.upsertDialog(id, *info.Dialog)
				m.post(func() {
					m.State.InviteLoading.Set(false)
					m.State.InviteModalOpen.Set(false)
				})
				m.openPeerWithTarget(id, info.Dialog.Peer, 0, "", "")
				m.showNotice("已加入「" + info.Dialog.Title + "」，已直接跳转")
				return
			}
			m.post(func() {
				m.State.InviteLoading.Set(false)
				m.State.InviteInfo.Set(info)
			})
		})
		return true
	}

	return false
}

// ConfirmJoinInvite imports the currently previewed private chat invite and opens the joined chat.
func (m *AccountManager) ConfirmJoinInvite() {
	info := m.State.InviteInfo.Peek()
	if info == nil || info.Hash == "" {
		return
	}
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.InviteLoading.Set(true)
		m.State.InviteError.Set("")
	})

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()
		dlg, err := b.ImportChatInvite(ctx, info.Hash)
		if err != nil {
			m.post(func() {
				m.State.InviteLoading.Set(false)
				m.State.InviteError.Set("加入失败：" + err.Error())
			})
			return
		}
		m.post(func() {
			m.State.InviteLoading.Set(false)
			m.State.InviteModalOpen.Set(false)
		})
		if dlg != nil {
			m.upsertDialog(id, *dlg)
			m.openPeerWithTarget(id, dlg.Peer, 0, "", "")
			m.showNotice("已加入「" + dlg.Title + "」")
		} else {
			m.showNotice("已提交加群请求")
		}
	})
}

// CloseInviteModal closes the private invite preview dialog.
func (m *AccountManager) CloseInviteModal() {
	m.post(func() {
		m.State.InviteModalOpen.Set(false)
		m.State.InviteLoading.Set(false)
		m.State.InviteError.Set("")
	})
}

// CloseBotAlert dismisses a bot callback alert modal.
func (m *AccountManager) CloseBotAlert() {
	m.post(func() {
		m.State.BotAlertOpen.Set(false)
	})
}

// JoinActivePeer joins the currently open unjoined public group/supergroup/channel.
func (m *AccountManager) JoinActivePeer() {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}
	m.JoinPeer(peer)
}

// JoinPeer invokes channels.joinChannel for an unjoined public group/supergroup/channel,
// handles admin-approval join requests (INVITE_REQUEST_SENT), and transitions the UI into
// active member mode once joined.
func (m *AccountManager) JoinPeer(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}
	if !m.joiningPeer.CompareAndSwap(false, true) {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil {
		m.mu.Unlock()
		m.joiningPeer.Store(false)
		return
	}
	existing, hasExisting := m.findDialogSnapshotLocked(rt, peer)
	b := rt.Backend
	m.mu.Unlock()

	if hasExisting && !existing.NotJoined {
		m.joiningPeer.Store(false)
		return
	}

	m.post(func() {
		m.State.JoiningPeer.Set(true)
	})

	m.goRun(func() {
		defer func() {
			m.joiningPeer.Store(false)
			m.post(func() {
				m.State.JoiningPeer.Set(false)
			})
		}()

		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()

		joinedDlg, pendingApproval, err := b.JoinPeer(ctx, peer)
		if err != nil {
			m.showNotice(formatJoinPeerError(err))
			return
		}

		if pendingApproval {
			m.mu.Lock()
			rt, ok := m.runtimes[id]
			if ok && rt.Cache != nil {
				dialogs := rt.Cache.Dialogs()
				updated := false
				for i := range dialogs {
					if dialogs[i].Peer == peer {
						dialogs[i].NotJoined = true
						dialogs[i].JoinRequest = true
						dialogs[i].JoinRequestSent = true
						updated = true
						break
					}
				}
				if updated {
					_ = rt.Cache.SaveDialogs(dialogs)
					stillActive := m.activeID == id
					m.mu.Unlock()
					if stillActive {
						m.post(func() {
							if m.State.ActiveAccountID.Peek() == id {
								m.State.Dialogs.Set(dialogs)
							}
						})
					}
				} else {
					m.mu.Unlock()
				}
			} else {
				m.mu.Unlock()
			}
			m.showNotice("已提交加入申请，等待管理员审批")
			return
		}

		var finalDlg domain.Dialog
		if hasExisting {
			finalDlg = existing
		} else {
			finalDlg = domain.Dialog{Peer: peer, LastMessageAt: time.Now()}
		}
		if joinedDlg != nil {
			finalDlg = mergeJoinedDialog(finalDlg, *joinedDlg)
		}
		finalDlg.NotJoined = false
		finalDlg.JoinRequestSent = false

		m.upsertDialog(id, finalDlg)
		m.loadHistoryAsync(id, peer)
		m.loadBotInfoAsync(id, peer)

		title := strings.TrimSpace(finalDlg.Title)
		if title == "" {
			title = peer.String()
		}
		m.showNotice("已加入「" + title + "」")
	})
}

func mergeJoinedDialog(base, fresh domain.Dialog) domain.Dialog {
	out := base
	if fresh.Peer != (domain.PeerKey{}) {
		out.Peer = fresh.Peer
	}
	if fresh.AccessHash != 0 {
		out.AccessHash = fresh.AccessHash
	}
	if fresh.Title != "" {
		out.Title = fresh.Title
	}
	if fresh.Username != "" {
		out.Username = fresh.Username
	}
	if fresh.AvatarColor != "" && out.AvatarColor == "" {
		out.AvatarColor = fresh.AvatarColor
	}
	if fresh.AvatarPhotoID != 0 {
		out.AvatarPhotoID = fresh.AvatarPhotoID
		out.AvatarDCID = fresh.AvatarDCID
		out.AvatarFileKey = fresh.AvatarFileKey
	}
	if fresh.AvatarLocalPath != "" {
		out.AvatarLocalPath = fresh.AvatarLocalPath
	}
	out.IsBroadcast = fresh.IsBroadcast
	out.IsMegagroup = fresh.IsMegagroup
	out.IsVerified = fresh.IsVerified
	out.JoinRequest = fresh.JoinRequest
	out.NotJoined = fresh.NotJoined
	if fresh.MemberCount > 0 {
		out.MemberCount = fresh.MemberCount
	}
	if fresh.LastMessageID > out.LastMessageID {
		out.LastMessageID = fresh.LastMessageID
		if fresh.LastMessageText != "" {
			out.LastMessageText = fresh.LastMessageText
		}
		if !fresh.LastMessageAt.IsZero() {
			out.LastMessageAt = fresh.LastMessageAt
		}
	}
	return out
}

// refreshPeerDialogInfoAsync refreshes live group/channel membership (NotJoined/Left),
// megagroup/broadcast classification, join-request flag, and participant count when opening a peer.
func (m *AccountManager) refreshPeerDialogInfoAsync(id domain.AccountID, peer domain.PeerKey) {
	if peer.IsZero() || (peer.Type != domain.PeerChannel && peer.Type != domain.PeerChat) {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 12*time.Second)
		defer cancel()

		fresh, err := b.GetPeerDialogInfo(ctx, peer)
		if err != nil || fresh == nil {
			return
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok || rt.Cache == nil {
			m.mu.Unlock()
			return
		}
		dialogs := rt.Cache.Dialogs()
		idx := findDialogIndex(dialogs, peer)
		changed := false
		if idx >= 0 {
			prev := dialogs[idx]
			merged := mergeJoinedDialog(prev, *fresh)
			if merged.NotJoined {
				merged.JoinRequestSent = prev.JoinRequestSent || fresh.JoinRequestSent
			} else {
				merged.JoinRequestSent = false
			}
			if merged.NotJoined != prev.NotJoined ||
				merged.IsBroadcast != prev.IsBroadcast ||
				merged.IsMegagroup != prev.IsMegagroup ||
				merged.JoinRequest != prev.JoinRequest ||
				merged.JoinRequestSent != prev.JoinRequestSent ||
				merged.MemberCount != prev.MemberCount ||
				merged.Title != prev.Title ||
				merged.Username != prev.Username ||
				merged.AccessHash != prev.AccessHash {
				dialogs[idx] = merged
				changed = true
			}
		} else {
			m.historyMu.Lock()
			isCurPeer := m.activePeer == peer
			m.historyMu.Unlock()
			if isCurPeer {
				dialogs = append(dialogs, *fresh)
				sortDialogs(dialogs)
				changed = true
			}
		}
		if !changed {
			m.mu.Unlock()
			return
		}
		_ = rt.Cache.SaveDialogs(dialogs)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == id {
					m.State.Dialogs.Set(dialogs)
				}
			})
		}
	})
}

func formatJoinPeerError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	upper := strings.ToUpper(msg)
	switch {
	case strings.Contains(upper, "CHANNELS_TOO_MUCH"), strings.Contains(upper, "USER_CHANNELS_TOO_MUCH"):
		return "加入失败：已加入的群组或频道数量达到上限"
	case strings.Contains(upper, "CHANNEL_PRIVATE"):
		return "加入失败：该群组或频道为私密会话，请通过有效邀请链接加入"
	case strings.Contains(upper, "USER_BANNED_IN_CHANNEL"):
		return "加入失败：当前账号已被限制加入该群组或频道"
	case strings.Contains(upper, "INVITE_HASH_EXPIRED"), strings.Contains(upper, "INVITE_HASH_INVALID"):
		return "加入失败：邀请链接无效或已过期"
	case strings.Contains(upper, "EOF"), strings.Contains(upper, "CONNECTION RESET"), strings.Contains(msg, "MTProto"):
		return "MTProto 连接已断开，请稍后重试加入"
	default:
		return "加入失败：" + msg
	}
}

func (m *AccountManager) handleSendNotMemberError(id domain.AccountID, peer domain.PeerKey, err error) {
	if err == nil || peer.Type != domain.PeerChannel {
		return
	}
	upper := strings.ToUpper(err.Error())
	if !strings.Contains(upper, "CHAT_GUEST_SEND_FORBIDDEN") &&
		!strings.Contains(upper, "USER_NOT_PARTICIPANT") &&
		!strings.Contains(upper, "CHANNEL_PRIVATE") {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	updated := false
	if idx >= 0 && !dialogs[idx].NotJoined {
		dialogs[idx].NotJoined = true
		_ = rt.Cache.SaveDialogs(dialogs)
		updated = true
	}
	stillActive := m.activeID == id
	m.mu.Unlock()

	if stillActive && updated {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == id {
				m.State.Dialogs.Set(dialogs)
			}
		})
	}
	m.showNotice("请先点击下方「加入群组」按钮后再发送消息")
}

func (m *AccountManager) upsertDialog(id domain.AccountID, dlg domain.Dialog) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	found := false
	for i := range dialogs {
		if dialogs[i].Peer == dlg.Peer {
			if dlg.AvatarLocalPath == "" && dialogs[i].AvatarLocalPath != "" {
				dlg.AvatarLocalPath = dialogs[i].AvatarLocalPath
			}
			dialogs[i] = dlg
			found = true
			break
		}
	}
	if !found {
		dialogs = append(dialogs, dlg)
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	stillActive := m.activeID == id
	m.mu.Unlock()

	if stillActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == id {
				m.State.Dialogs.Set(dialogs)
			}
		})
		if dlg.AvatarPhotoID != 0 && dlg.AvatarLocalPath == "" {
			m.autoPrefetchDialogAvatars(id, []domain.Dialog{dlg})
		}
	}
}

func (m *AccountManager) openPeerWithTarget(id domain.AccountID, peer domain.PeerKey, postID int64, prefillText string, startParam string) {
	m.SelectPeer(peer)
	m.post(func() {
		m.State.HighlightedMsgID.Set(postID)
		if prefillText != "" {
			m.State.Draft.Set(prefillText)
		}
	})
	if postID > 0 {
		m.RequestScrollToMessage(peer, postID)
		m.showNotice(fmt.Sprintf("已定位至消息 #%d", postID))
	}
	if strings.TrimSpace(startParam) != "" {
		m.mu.Lock()
		rt, ok := m.runtimes[id]
		var b interface {
			StartBot(ctx context.Context, botPeer domain.PeerKey, startParam string) error
		}
		if ok {
			b = rt.Backend
		}
		m.mu.Unlock()
		if b != nil {
			m.goRun(func() {
				ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
				defer cancel()
				if err := b.StartBot(ctx, peer, startParam); err == nil {
					m.loadHistoryAsync(id, peer)
					m.loadBotInfoAsync(id, peer)
				}
			})
		}
	}
}

func (m *AccountManager) sendTextToPeer(peer domain.PeerKey, text string, replyTo int64, replyPreview string) {
	text = strings.TrimSpace(text)
	if text == "" || peer.IsZero() {
		return
	}
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	localID := -m.nextLocalID.Add(1)
	randomID := time.Now().UnixNano()
	optimistic := domain.Message{
		ID:           localID,
		LocalID:      localID,
		Peer:         peer,
		SenderID:     rt.Profile.UserID,
		SenderName:   rt.Profile.DisplayName(),
		Outgoing:     true,
		Date:         time.Now(),
		ReplyToID:    replyTo,
		ReplyPreview: replyPreview,
		Text:         text,
		Status:       domain.StatusSending,
		RandomID:     randomID,
	}
	msgs := append(rt.Cache.Messages(peer), optimistic)
	_ = rt.Cache.SaveMessages(peer, msgs)
	_ = rt.Cache.SaveDraft(peer, "")

	dialogs := rt.Cache.Dialogs()
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			dialogs[i].LastMessageID = localID
			dialogs[i].LastMessageSender = optimistic.SenderName
			dialogs[i].LastMessageText = text
			dialogs[i].LastMessageAt = optimistic.Date
			dialogs[i].Draft = ""
			break
		}
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.Draft.Set("")
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		if m.State.ActivePeer.Peek() == peer {
			m.State.Messages.Set(msgs)
		}
		m.State.Dialogs.Set(dialogs)
	})

	if b == nil {
		return
	}
	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		sent, err := b.SendMessage(ctx, peer, text, replyTo, randomID)
		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		cur := rt.Cache.Messages(peer)
		for i := range cur {
			if cur[i].LocalID == localID {
				if err != nil {
					cur[i].Status = domain.StatusFailed
				} else if sent != nil {
					cur[i].ID = sent.ID
					cur[i].Date = sent.Date
					cur[i].Status = domain.StatusSent
				}
				break
			}
		}
		_ = rt.Cache.SaveMessages(peer, cur)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				if m.State.ActivePeer.Peek() == peer {
					m.State.Messages.Set(cur)
				}
			})
			if err != nil {
				m.handleSendNotMemberError(id, peer, err)
			}
		}
	})
}
