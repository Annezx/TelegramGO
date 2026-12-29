package mock

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
)

const demoBotPeerID int64 = 2005

func demoBotDialog(now time.Time) domain.Dialog {
	return domain.Dialog{
		Peer:            domain.PeerKey{Type: domain.PeerUser, ID: demoBotPeerID},
		Title:           "TelegramGO 助手 Bot",
		Username:        "telegramgo_bot",
		AvatarColor:     "#6366F1",
		AvatarPhotoID:   7002005,
		AvatarFileKey:   "mock_avatar_bot_2005_7002005",
		IsBot:           true,
		IsVerified:      true,
		LastMessageID:   502,
		LastMessageText: "点击下方按钮或输入框左侧「菜单」体验完整机器人指令与短链跳转",
		LastMessageAt:   now.Add(-12 * time.Minute),
		UnreadCount:     1,
	}
}

func demoBotMessages(now time.Time) []domain.Message {
	p := domain.PeerKey{Type: domain.PeerUser, ID: demoBotPeerID}
	return []domain.Message{
		{
			ID:         501,
			Peer:       p,
			SenderID:   demoBotPeerID,
			SenderName: "TelegramGO 助手 Bot",
			Outgoing:   false,
			Date:       now.Add(-15 * time.Minute),
			Text:       "你好！我是 TelegramGO 官方演示机器人。支持内联回调按钮、底部回复键盘、斜杠指令菜单与短链直达（例如 t.me/go_mtproto_news/302 或 tg://join?invite=TelegramGO_VIP ）。",
			ReplyMarkup: &domain.ReplyMarkup{
				Kind: domain.MarkupInline,
				Rows: []domain.KeyboardRow{
					{
						{Text: "📊 查询节点状态", Kind: domain.BtnCallback, Style: domain.BtnStylePrimary, CallbackData: []byte("status")},
						{Text: "✅ 每日签到", Kind: domain.BtnCallback, Style: domain.BtnStyleSuccess, CallbackData: []byte("checkin")},
					},
					{
						{Text: "📢 跳转技术周刊", Kind: domain.BtnURL, URL: "https://t.me/go_mtproto_news/302"},
						{Text: "📋 复制邀请码", Kind: domain.BtnCopy, CopyText: "TG-GO-2026"},
					},
					{
						{Text: "🌐 MyGo 官网", Kind: domain.BtnURL, URL: "https://mygo.run"},
						{Text: "🔍 快捷搜索", Kind: domain.BtnSwitchInline, SwitchQuery: "status ", SwitchSamePeer: true},
					},
				},
			},
			Status: domain.StatusSent,
		},
		{
			ID:         502,
			Peer:       p,
			SenderID:   demoBotPeerID,
			SenderName: "TelegramGO 助手 Bot",
			Outgoing:   false,
			Date:       now.Add(-12 * time.Minute),
			Text:       "点击下方按钮或输入框左侧「菜单」体验完整机器人指令与短链跳转",
			ReplyMarkup: &domain.ReplyMarkup{
				Kind:        domain.MarkupReply,
				Resize:      true,
				Persistent:  true,
				Placeholder: "选择机器人快捷指令或输入 /…",
				Rows: []domain.KeyboardRow{
					{
						{Text: "📊 系统概览", Kind: domain.BtnText},
						{Text: "🔗 测试短链", Kind: domain.BtnText},
					},
					{
						{Text: "❓ 指令帮助", Kind: domain.BtnText},
						{Text: "❌ 隐藏键盘", Kind: domain.BtnText},
					},
				},
			},
			Status: domain.StatusSent,
		},
	}
}

func demoBotCommands() *domain.BotInfo {
	return &domain.BotInfo{
		UserID:      demoBotPeerID,
		Username:    "telegramgo_bot",
		Description: "TelegramGO 多账号客户端官方交互演示机器人",
		Commands: []domain.BotCommand{
			{Command: "start", Description: "开始对话并展示欢迎卡片"},
			{Command: "menu", Description: "打开交互式内联按钮面板"},
			{Command: "status", Description: "查看当前客户端与同步状态"},
			{Command: "links", Description: "发送 t.me 与 tg:// 测试短链合集"},
			{Command: "keyboard", Description: "展开底部机器人快捷回复键盘"},
			{Command: "hide", Description: "收起底部自定义回复键盘"},
			{Command: "help", Description: "查看全部机器人命令说明"},
		},
		MenuButton: &domain.BotMenuButton{
			Kind: domain.BotMenuWebView,
			Text: "打开控制面板",
			URL:  "https://mygo.run",
		},
	}
}

// LoadBotInfo returns seeded bot commands and menu button metadata for bot peers and groups with bots.
func (c *Client) LoadBotInfo(_ context.Context, peer domain.PeerKey) (*domain.BotInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if peer.Type == domain.PeerUser && peer.ID == demoBotPeerID {
		return demoBotCommands(), nil
	}
	for _, d := range c.dialogs {
		if d.Peer == peer && d.IsBot {
			return &domain.BotInfo{
				UserID:   peer.ID,
				Username: d.Username,
				Commands: []domain.BotCommand{
					{Command: "start", Description: "启动机器人"},
					{Command: "help", Description: "获取帮助"},
				},
				MenuButton: &domain.BotMenuButton{Kind: domain.BotMenuCommands},
			}, nil
		}
		if d.Peer == peer && d.Peer.Type == domain.PeerChat {
			// Demonstrate group slash commands too.
			return &domain.BotInfo{
				Commands: []domain.BotCommand{
					{Command: "status", Description: "群机器人：查询构建状态"},
					{Command: "release", Description: "群机器人：查看最新版本"},
				},
				MenuButton: &domain.BotMenuButton{Kind: domain.BotMenuCommands},
			}, nil
		}
	}
	return nil, nil
}

// PressInlineCallback simulates Telegram's messages.getBotCallbackAnswer response in mock mode.
func (c *Client) PressInlineCallback(_ context.Context, peer domain.PeerKey, msgID int64, data []byte, isGame bool) (*domain.BotCallbackResult, error) {
	if isGame {
		return &domain.BotCallbackResult{
			Message: "🎮 演示模式暂不支持启动内嵌游戏",
		}, nil
	}
	action := string(data)
	switch action {
	case "status":
		return &domain.BotCallbackResult{
			Message: "✅ DC5 在线 · SQLite WAL 正常 · 仅活跃账号保活中",
		}, nil
	case "checkin":
		c.mu.Lock()
		c.nextMsgID++
		reply := domain.Message{
			ID:         c.nextMsgID,
			Peer:       peer,
			SenderID:   demoBotPeerID,
			SenderName: "TelegramGO 助手 Bot",
			Outgoing:   false,
			Date:       time.Now(),
			Text:       fmt.Sprintf("🎉 签到成功！（触发自消息 #%d 的内联回调按钮）", msgID),
			Status:     domain.StatusSent,
		}
		c.messages[peer.String()] = append(c.messages[peer.String()], reply)
		c.refreshDialogSummaryLocked(peer)
		c.mu.Unlock()
		c.emit(domain.Event{Kind: domain.EventNewMessage, Peer: peer, Message: &reply})
		return &domain.BotCallbackResult{
			Message: "签到成功 +10 积分",
		}, nil
	default:
		return &domain.BotCallbackResult{
			Message: fmt.Sprintf("已执行回调指令: %s", action),
		}, nil
	}
}

// GetMessage returns the latest mock message snapshot by peer and message ID.
func (c *Client) GetMessage(_ context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.messages[peer.String()] {
		if m.ID == msgID {
			cp := m
			return &cp, nil
		}
	}
	return nil, nil
}

// StartBot starts a demo bot chat with an optional start parameter.
func (c *Client) StartBot(ctx context.Context, botPeer domain.PeerKey, startParam string) error {
	text := "/start"
	if strings.TrimSpace(startParam) != "" {
		text = "/start " + strings.TrimSpace(startParam)
	}
	_, err := c.SendMessage(ctx, botPeer, text, 0, 0)
	return err
}

// ResolveUsername resolves an existing mock dialog by username or creates a new unjoined preview group/channel dialog.
func (c *Client) ResolveUsername(_ context.Context, username string) (*domain.Dialog, error) {
	username = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if username == "" {
		return nil, errors.New("用户名为空")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.dialogs {
		if strings.EqualFold(d.Username, username) {
			cp := d
			return &cp, nil
		}
	}
	for _, d := range c.previewDialogs {
		if strings.EqualFold(d.Username, username) {
			cp := d
			return &cp, nil
		}
	}
	// Dynamically materialize an unjoined public supergroup/channel preview (or bot user) for t.me/<username>.
	isBot := strings.HasSuffix(username, "bot")
	peerType := domain.PeerChannel
	if isBot {
		peerType = domain.PeerUser
	}
	var id int64 = 8000
	for i := 0; i < len(username); i++ {
		id = id*31 + int64(username[i])
	}
	if id < 0 {
		id = -id
	}
	id = 8000 + (id % 90000)
	peer := domain.PeerKey{Type: peerType, ID: id}
	isBroadcast := !isBot && (strings.Contains(username, "channel") || strings.Contains(username, "news"))
	isMegagroup := !isBot && !isBroadcast
	joinRequest := !isBot && (strings.Contains(username, "approval") || strings.Contains(username, "request"))
	memberCount := 0
	if !isBot {
		memberCount = 128
	}
	dlg := domain.Dialog{
		Peer:            peer,
		Title:           "@" + username,
		Username:        username,
		AvatarColor:     "#0EA5E9",
		IsBot:           isBot,
		IsBroadcast:     isBroadcast,
		IsMegagroup:     isMegagroup,
		NotJoined:       !isBot,
		JoinRequest:     joinRequest,
		MemberCount:     memberCount,
		LastMessageID:   1,
		LastMessageText: "通过 Telegram 短链解析打开的会话",
		LastMessageAt:   time.Now(),
	}
	if isBot {
		c.dialogs = append(c.dialogs, dlg)
	} else {
		c.previewDialogs[peer.String()] = dlg
	}
	c.messages[peer.String()] = []domain.Message{
		{
			ID:         1,
			Peer:       peer,
			SenderName: dlg.Title,
			Outgoing:   false,
			Date:       time.Now(),
			Text:       fmt.Sprintf("已通过短链 t.me/%s 解析并进入会话。", username),
			Status:     domain.StatusSent,
		},
	}
	return &dlg, nil
}

// JoinPeer joins an unjoined preview supergroup/channel in mock mode.
func (c *Client) JoinPeer(_ context.Context, peer domain.PeerKey) (*domain.Dialog, bool, error) {
	if peer.IsZero() {
		return nil, false, errors.New("会话标识无效")
	}
	if peer.Type != domain.PeerChannel {
		return nil, false, errors.New("当前仅支持直接加入公开群组或频道")
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].NotJoined = false
			c.dialogs[i].JoinRequestSent = false
			cp := c.dialogs[i]
			return &cp, false, nil
		}
	}

	dlg, ok := c.previewDialogs[peer.String()]
	if !ok {
		return nil, false, errors.New("未找到该群组或频道")
	}
	if dlg.JoinRequest {
		dlg.JoinRequestSent = true
		c.previewDialogs[peer.String()] = dlg
		return nil, true, nil
	}

	dlg.NotJoined = false
	dlg.JoinRequestSent = false
	dlg.MemberCount++
	now := time.Now()
	c.nextMsgID++
	welcome := domain.Message{
		ID:         c.nextMsgID,
		Peer:       peer,
		SenderName: dlg.Title,
		Outgoing:   false,
		Date:       now,
		Text:       fmt.Sprintf("欢迎加入 %s！现在可以正常接收更新与参与讨论。", dlg.Title),
		Status:     domain.StatusSent,
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], welcome)
	dlg.LastMessageID = welcome.ID
	dlg.LastMessageText = welcome.Text
	dlg.LastMessageAt = now
	delete(c.previewDialogs, peer.String())
	c.dialogs = append(c.dialogs, dlg)
	cp := dlg
	return &cp, false, nil
}

// GetPeerDialogInfo returns live mock membership and metadata for a peer.
func (c *Client) GetPeerDialogInfo(_ context.Context, peer domain.PeerKey) (*domain.Dialog, error) {
	if peer.IsZero() {
		return nil, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.dialogs {
		if d.Peer == peer {
			cp := d
			return &cp, nil
		}
	}
	if d, ok := c.previewDialogs[peer.String()]; ok {
		cp := d
		return &cp, nil
	}
	return nil, nil
}

// CheckChatInvite simulates messages.checkChatInvite for t.me/+hash and tg://join?invite=hash links.
func (c *Client) CheckChatInvite(_ context.Context, hash string) (*domain.ChatInviteInfo, error) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return nil, errors.New("邀请链接无效")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	peer := inviteHashPeer(hash)
	for _, d := range c.dialogs {
		if d.Peer == peer {
			cp := d
			return &domain.ChatInviteInfo{
				Hash:          hash,
				Title:         d.Title,
				AlreadyJoined: true,
				Dialog:        &cp,
			}, nil
		}
	}
	title := "TelegramGO 内测交流群"
	if hash != "TelegramGO_VIP" {
		title = "私密邀请群组 (" + hash + ")"
	}
	return &domain.ChatInviteInfo{
		Hash:              hash,
		Title:             title,
		About:             "通过 tg://join 或 t.me/+ 短链受邀加入的私密交流群。",
		ParticipantsCount: 128,
		IsChannel:         true,
		AlreadyJoined:     false,
	}, nil
}

// ImportChatInvite joins the invited private mock group and returns the newly added Dialog.
func (c *Client) ImportChatInvite(_ context.Context, hash string) (*domain.Dialog, error) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return nil, errors.New("邀请链接无效")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	peer := inviteHashPeer(hash)
	for _, d := range c.dialogs {
		if d.Peer == peer {
			cp := d
			return &cp, nil
		}
	}
	title := "TelegramGO 内测交流群"
	if hash != "TelegramGO_VIP" {
		title = "私密邀请群组 (" + hash + ")"
	}
	now := time.Now()
	dlg := domain.Dialog{
		Peer:            peer,
		Title:           title,
		AvatarColor:     "#10B981",
		IsMegagroup:     true,
		MemberCount:     129,
		LastMessageID:   901,
		LastMessageText: "欢迎通过私密邀请短链加入本群！",
		LastMessageAt:   now,
	}
	c.dialogs = append(c.dialogs, dlg)
	c.messages[peer.String()] = []domain.Message{
		{
			ID:         901,
			Peer:       peer,
			SenderName: title,
			Outgoing:   false,
			Date:       now,
			Text:       "欢迎通过私密邀请短链加入本群！",
			Status:     domain.StatusSent,
		},
	}
	return &dlg, nil
}

func inviteHashPeer(hash string) domain.PeerKey {
	var id int64 = 9100
	for i := 0; i < len(hash); i++ {
		id = id*33 + int64(hash[i])
	}
	if id < 0 {
		id = -id
	}
	return domain.PeerKey{Type: domain.PeerChannel, ID: 9000 + (id % 90000)}
}

func (c *Client) emitDemoBotReply(peer domain.PeerKey, incoming string) {
	if peer.Type != domain.PeerUser || peer.ID != demoBotPeerID {
		return
	}
	cmd := strings.ToLower(strings.TrimSpace(incoming))
	var (
		replyText string
		markup    *domain.ReplyMarkup
	)
	switch {
	case strings.HasPrefix(cmd, "/start"):
		param := strings.TrimSpace(strings.TrimPrefix(incoming, "/start"))
		if param != "" {
			replyText = fmt.Sprintf("🚀 已收到深链启动参数：%s！欢迎体验 TelegramGO 机器人菜单。", param)
		} else {
			replyText = "👋 欢迎使用 TelegramGO 助手 Bot！点击下方内联按钮或左下角「菜单」尝试各项指令。"
		}
		markup = demoBotMessages(time.Now())[0].ReplyMarkup
	case cmd == "/menu":
		replyText = "📋 已为你打开交互式菜单："
		markup = demoBotMessages(time.Now())[0].ReplyMarkup
	case cmd == "/status" || incoming == "📊 系统概览":
		replyText = "📊 当前状态：活跃账号直连正常 · SQLite FTS5 已启用 · 支持图片/视频预览与 tg:// 短链。"
	case cmd == "/links" || incoming == "🔗 测试短链":
		replyText = "🔗 点击任意短链测试应用内跳转：\n• 频道消息：https://t.me/go_mtproto_news/302\n• 私密邀请：tg://join?invite=TelegramGO_VIP\n• 代理配置：tg://socks?server=127.0.0.1&port=1080"
	case cmd == "/keyboard":
		replyText = "⌨️ 已展开底部自定义回复键盘。"
		markup = demoBotMessages(time.Now())[1].ReplyMarkup
	case cmd == "/hide" || incoming == "❌ 隐藏键盘":
		replyText = "✅ 已隐藏底部自定义回复键盘（输入 /keyboard 可重新展开）。"
		markup = &domain.ReplyMarkup{Kind: domain.MarkupHide}
	case cmd == "/help" || incoming == "❓ 指令帮助":
		replyText = "可用命令：/start /menu /status /links /keyboard /hide /help"
	default:
		return
	}

	c.mu.Lock()
	c.nextMsgID++
	reply := domain.Message{
		ID:          c.nextMsgID,
		Peer:        peer,
		SenderID:    demoBotPeerID,
		SenderName:  "TelegramGO 助手 Bot",
		Outgoing:    false,
		Date:        time.Now(),
		Text:        replyText,
		ReplyMarkup: markup,
		Status:      domain.StatusSent,
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], reply)
	c.refreshDialogSummaryLocked(peer)
	c.mu.Unlock()

	c.emit(domain.Event{
		Kind:    domain.EventNewMessage,
		Peer:    peer,
		Message: &reply,
	})
}
