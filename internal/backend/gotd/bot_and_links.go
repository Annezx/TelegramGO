package gotd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// LoadBotInfo fetches bot commands and menu button configuration for a bot peer,
// or aggregates bot commands inside a group / supergroup.
func (c *Client) LoadBotInfo(ctx context.Context, peer domain.PeerKey) (*domain.BotInfo, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}

	switch peer.Type {
	case domain.PeerUser:
		hash := c.resolveAccessHash(peer)
		res, err := api.UsersGetFullUser(ctx, &tg.InputUser{UserID: peer.ID, AccessHash: hash})
		if err != nil {
			return nil, err
		}
		var username string
		var isBot bool
		for _, u := range res.Users {
			if user, ok := u.(*tg.User); ok && user.ID == peer.ID {
				username = user.Username
				isBot = user.Bot
				break
			}
		}
		bi, hasBot := res.FullUser.GetBotInfo()
		if !hasBot && !isBot {
			return nil, nil
		}
		return convertBotInfo(bi, username), nil

	case domain.PeerChat:
		res, err := api.MessagesGetFullChat(ctx, peer.ID)
		if err != nil {
			return nil, err
		}
		full, ok := res.FullChat.(*tg.ChatFull)
		if !ok {
			return nil, nil
		}
		bots, ok := full.GetBotInfo()
		if !ok || len(bots) == 0 {
			return nil, nil
		}
		return aggregateBotInfos(bots), nil

	case domain.PeerChannel:
		hash := c.resolveAccessHash(peer)
		res, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: peer.ID, AccessHash: hash})
		if err != nil {
			return nil, err
		}
		full, ok := res.FullChat.(*tg.ChannelFull)
		if !ok {
			return nil, nil
		}
		bots := full.GetBotInfo()
		if len(bots) == 0 {
			return nil, nil
		}
		return aggregateBotInfos(bots), nil
	}
	return nil, nil
}

// PressInlineCallback sends messages.getBotCallbackAnswer for an inline keyboard callback or game button.
func (c *Client) PressInlineCallback(ctx context.Context, peer domain.PeerKey, msgID int64, data []byte, isGame bool) (*domain.BotCallbackResult, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	req := buildBotCallbackRequest(inputPeer, msgID, data, isGame)
	ans, err := api.MessagesGetBotCallbackAnswer(ctx, req)
	if err != nil {
		return nil, err
	}
	msg, _ := ans.GetMessage()
	rawURL, _ := ans.GetURL()
	return &domain.BotCallbackResult{
		Message: msg,
		URL:     rawURL,
		Alert:   ans.Alert,
	}, nil
}

func buildBotCallbackRequest(inputPeer tg.InputPeerClass, msgID int64, data []byte, isGame bool) *tg.MessagesGetBotCallbackAnswerRequest {
	req := &tg.MessagesGetBotCallbackAnswerRequest{
		Peer:  inputPeer,
		MsgID: int(msgID),
	}
	if isGame {
		req.SetGame(true)
	} else {
		if data == nil {
			data = []byte{}
		}
		req.SetData(data)
	}
	return req
}

// GetMessage fetches the latest server copy of a single message so stale inline keyboards
// and expired Telegram FileReferences can be refreshed reliably.
func (c *Client) GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	if peer.IsZero() || msgID <= 0 {
		return nil, nil
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: int(msgID)}}
	var resp tg.MessagesMessagesClass
	if peer.Type == domain.PeerChannel {
		hash := c.resolveAccessHash(peer)
		if hash == 0 {
			if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, 0); ok {
				hash = recovered
			}
		}
		resp, err = api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: peer.ID, AccessHash: hash},
			ID:      ids,
		})
		if err != nil && isPeerAccessHashError(err) {
			if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, hash); ok {
				resp, err = api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
					Channel: &tg.InputChannel{ChannelID: peer.ID, AccessHash: recovered},
					ID:      ids,
				})
			}
		}
	} else {
		resp, err = api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		return nil, err
	}

	var (
		rawMessages []tg.MessageClass
		rawUsers    []tg.UserClass
		rawChats    []tg.ChatClass
	)
	switch r := resp.(type) {
	case *tg.MessagesMessages:
		rawMessages, rawUsers, rawChats = r.Messages, r.Users, r.Chats
	case *tg.MessagesMessagesSlice:
		rawMessages, rawUsers, rawChats = r.Messages, r.Users, r.Chats
	case *tg.MessagesChannelMessages:
		rawMessages, rawUsers, rawChats = r.Messages, r.Users, r.Chats
	}

	names := make(map[int64]string, len(rawUsers))
	for _, u := range rawUsers {
		if user, ok := u.(*tg.User); ok {
			names[user.ID] = c.rememberUser(user)
		}
	}
	c.rememberChats(rawChats)
	for _, m := range rawMessages {
		if msg, ok := m.(*tg.Message); ok && int64(msg.ID) == msgID {
			converted := c.convertMessage(peer, msg, names)
			return &converted, nil
		}
	}
	return nil, nil
}

// StartBot starts a bot chat using messages.startBot when a deep-link start parameter is provided,
// or sends "/start" directly when startParam is empty.
func (c *Client) StartBot(ctx context.Context, botPeer domain.PeerKey, startParam string) error {
	if strings.TrimSpace(startParam) == "" {
		_, err := c.SendMessage(ctx, botPeer, "/start", 0, 0)
		return err
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	hash := c.resolveAccessHash(botPeer)
	inputPeer, err := c.toInputPeer(botPeer)
	if err != nil {
		return err
	}
	_, err = api.MessagesStartBot(ctx, &tg.MessagesStartBotRequest{
		Bot:        &tg.InputUser{UserID: botPeer.ID, AccessHash: hash},
		Peer:       inputPeer,
		RandomID:   time.Now().UnixNano(),
		StartParam: startParam,
	})
	return err
}

// ResolveUsername resolves a public @username (from t.me/<username> or tg://resolve?domain=...) into a Dialog.
func (c *Client) ResolveUsername(ctx context.Context, username string) (*domain.Dialog, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if username == "" {
		return nil, errors.New("用户名为空")
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{
		Username: username,
	})
	if err != nil {
		return nil, err
	}
	peer := tgPeerToKey(res.Peer)
	if peer.IsZero() {
		return nil, fmt.Errorf("未找到 @%s", username)
	}

	dlg := c.dialogFromResolvedEntities(peer, res.Users, res.Chats)
	if dlg == nil {
		return nil, fmt.Errorf("无法解析 @%s 的会话信息", username)
	}
	return dlg, nil
}

// CheckChatInvite inspects a private chat/channel invite link hash via messages.checkChatInvite.
func (c *Client) CheckChatInvite(ctx context.Context, hash string) (*domain.ChatInviteInfo, error) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return nil, errors.New("邀请链接 hash 为空")
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesCheckChatInvite(ctx, hash)
	if err != nil {
		return nil, err
	}
	switch inv := res.(type) {
	case *tg.ChatInviteAlready:
		dlg := c.dialogFromChatClass(inv.Chat)
		title := ""
		if dlg != nil {
			title = dlg.Title
		}
		return &domain.ChatInviteInfo{
			Hash:          hash,
			Title:         title,
			AlreadyJoined: true,
			Dialog:        dlg,
		}, nil

	case *tg.ChatInvite:
		about, _ := inv.GetAbout()
		return &domain.ChatInviteInfo{
			Hash:              hash,
			Title:             inv.Title,
			About:             about,
			ParticipantsCount: inv.ParticipantsCount,
			IsChannel:         inv.Channel,
			IsBroadcast:       inv.Broadcast,
			RequestNeeded:     inv.RequestNeeded,
			AlreadyJoined:     false,
		}, nil

	case *tg.ChatInvitePeek:
		dlg := c.dialogFromChatClass(inv.Chat)
		title := ""
		if dlg != nil {
			title = dlg.Title
		}
		return &domain.ChatInviteInfo{
			Hash:          hash,
			Title:         title,
			AlreadyJoined: false,
			Dialog:        dlg,
		}, nil
	}
	return nil, errors.New("不支持的邀请链接类型")
}

// ImportChatInvite joins a private chat/channel via invite hash and extracts the resulting Dialog.
// Returns (nil, nil) when Telegram responds with INVITE_REQUEST_SENT (pending administrator approval).
func (c *Client) ImportChatInvite(ctx context.Context, hash string) (*domain.Dialog, error) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return nil, errors.New("邀请链接 hash 为空")
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesImportChatInvite(ctx, hash)
	if err != nil {
		if isInviteRequestSentError(err) {
			return nil, nil
		}
		if isAlreadyParticipantError(err) {
			if info, cerr := c.CheckChatInvite(ctx, hash); cerr == nil && info != nil && info.Dialog != nil {
				dlg := *info.Dialog
				dlg.NotJoined = false
				dlg.JoinRequestSent = false
				return &dlg, nil
			}
			return nil, nil
		}
		return nil, err
	}
	dlg, err := c.extractJoinedDialogFromResult(res, domain.PeerKey{})
	if err != nil {
		return nil, err
	}
	if dlg != nil {
		dlg.NotJoined = false
		dlg.JoinRequestSent = false
	}
	return dlg, nil
}

// JoinPeer joins a public group/supergroup/channel via MTProto channels.joinChannel.
// When administrator approval is required (INVITE_REQUEST_SENT), pendingApproval is true with err == nil.
func (c *Client) JoinPeer(ctx context.Context, peer domain.PeerKey) (*domain.Dialog, bool, error) {
	if peer.IsZero() {
		return nil, false, errors.New("会话标识无效")
	}
	if peer.Type != domain.PeerChannel {
		return nil, false, errors.New("当前仅支持直接加入公开群组或频道")
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, false, err
	}

	hash := c.resolveAccessHash(peer)
	if hash == 0 {
		if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, 0); ok {
			hash = recovered
		}
	}

	res, err := api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{
		Channel: &tg.InputChannel{
			ChannelID:  peer.ID,
			AccessHash: hash,
		},
	})
	if err != nil && isPeerAccessHashError(err) {
		if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, hash); ok {
			res, err = api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{
				Channel: &tg.InputChannel{
					ChannelID:  peer.ID,
					AccessHash: recovered,
				},
			})
		}
	}
	if err != nil {
		if isInviteRequestSentError(err) {
			return nil, true, nil
		}
		if isAlreadyParticipantError(err) {
			dlg, _ := c.GetPeerDialogInfo(ctx, peer)
			if dlg != nil {
				dlg.NotJoined = false
				dlg.JoinRequestSent = false
			}
			return dlg, false, nil
		}
		return nil, false, err
	}

	dlg, err := c.extractJoinedDialogFromResult(res, peer)
	if err != nil {
		return nil, false, err
	}
	if dlg == nil {
		dlg, _ = c.GetPeerDialogInfo(ctx, peer)
	}
	if dlg != nil {
		dlg.NotJoined = false
		dlg.JoinRequestSent = false
	}
	return dlg, false, nil
}

// GetPeerDialogInfo fetches live channel/group metadata (Left/NotJoined, Megagroup/Broadcast,
// JoinRequest, and authoritative participant count) so newly entered or cached groups always
// reflect real membership status.
func (c *Client) GetPeerDialogInfo(ctx context.Context, peer domain.PeerKey) (*domain.Dialog, error) {
	if peer.IsZero() {
		return nil, nil
	}
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}

	switch peer.Type {
	case domain.PeerChannel:
		hash := c.resolveAccessHash(peer)
		if hash == 0 {
			if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, 0); ok {
				hash = recovered
			}
		}
		res, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{
			ChannelID:  peer.ID,
			AccessHash: hash,
		})
		if err != nil && isPeerAccessHashError(err) {
			if recovered, ok := c.recoverPeerAccessHash(ctx, api, peer, hash); ok {
				res, err = api.ChannelsGetFullChannel(ctx, &tg.InputChannel{
					ChannelID:  peer.ID,
					AccessHash: recovered,
				})
			}
		}
		if err != nil {
			return nil, err
		}
		var dlg *domain.Dialog
		for _, ch := range res.Chats {
			if cand := c.dialogFromChatClass(ch); cand != nil && cand.Peer == peer {
				dlg = cand
				break
			}
		}
		if dlg == nil {
			return nil, nil
		}
		if full, ok := res.FullChat.(*tg.ChannelFull); ok {
			if cnt, hasCnt := full.GetParticipantsCount(); hasCnt && cnt > 0 {
				dlg.MemberCount = cnt
			}
		}
		return dlg, nil

	case domain.PeerChat:
		res, err := api.MessagesGetFullChat(ctx, peer.ID)
		if err != nil {
			return nil, err
		}
		for _, ch := range res.Chats {
			if cand := c.dialogFromChatClass(ch); cand != nil && cand.Peer == peer {
				return cand, nil
			}
		}
		return nil, nil
	}
	return nil, nil
}

func (c *Client) extractJoinedDialogFromResult(res tg.MessagesChatInviteJoinResultClass, wantPeer domain.PeerKey) (*domain.Dialog, error) {
	switch r := res.(type) {
	case *tg.MessagesChatInviteJoinResultOk:
		var chats []tg.ChatClass
		switch u := r.Updates.(type) {
		case *tg.Updates:
			chats = u.Chats
		case *tg.UpdatesCombined:
			chats = u.Chats
		}
		var fallback *domain.Dialog
		for _, ch := range chats {
			dlg := c.dialogFromChatClass(ch)
			if dlg == nil {
				continue
			}
			if !wantPeer.IsZero() && dlg.Peer == wantPeer {
				return dlg, nil
			}
			if fallback == nil {
				fallback = dlg
			}
		}
		return fallback, nil
	case *tg.MessagesChatInviteJoinResultWebView:
		return nil, errors.New("该群组/频道需要通过网页验证后加入")
	default:
		return nil, errors.New("该群组/频道需要通过网页验证后加入")
	}
}

func isInviteRequestSentError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToUpper(err.Error()), "INVITE_REQUEST_SENT")
}

func isAlreadyParticipantError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToUpper(err.Error()), "USER_ALREADY_PARTICIPANT")
}

func (c *Client) dialogFromResolvedEntities(peer domain.PeerKey, users []tg.UserClass, chats []tg.ChatClass) *domain.Dialog {
	switch peer.Type {
	case domain.PeerUser:
		for _, u := range users {
			user, ok := u.(*tg.User)
			if !ok || user.ID != peer.ID {
				continue
			}
			title := c.rememberUser(user)
			accessHash := user.AccessHash
			if user.Min || accessHash == 0 {
				accessHash = c.resolveAccessHash(peer)
			}
			dlg := &domain.Dialog{
				Peer:          peer,
				AccessHash:    accessHash,
				Title:         title,
				Username:      user.Username,
				AvatarColor:   pickColor(peer.ID),
				IsBot:         user.Bot,
				IsVerified:    user.Verified,
				LastMessageAt: time.Now(),
			}
			if _, online := user.Status.(*tg.UserStatusOnline); online {
				dlg.IsOnline = true
			}
			if p, ok := user.Photo.(*tg.UserProfilePhoto); ok && p.PhotoID != 0 {
				dlg.AvatarPhotoID = p.PhotoID
				dlg.AvatarDCID = p.DCID
				dlg.AvatarFileKey = fmt.Sprintf("avatar_user_%d_%d", user.ID, p.PhotoID)
				if c.cfg.Cache != nil {
					if cached, found := c.cfg.Cache.LookupMedia(dlg.AvatarFileKey); found {
						dlg.AvatarLocalPath = cached
					}
				}
			}
			return dlg
		}
	case domain.PeerChat, domain.PeerChannel:
		for _, ch := range chats {
			if dlg := c.dialogFromChatClass(ch); dlg != nil && dlg.Peer == peer {
				return dlg
			}
		}
	}
	return nil
}

func (c *Client) dialogFromChatClass(ch tg.ChatClass) *domain.Dialog {
	switch v := ch.(type) {
	case *tg.Chat:
		peer := domain.PeerKey{Type: domain.PeerChat, ID: v.ID}
		c.rememberPeerFull(peer, 0, v.Title, "")
		dlg := &domain.Dialog{
			Peer:          peer,
			Title:         v.Title,
			AvatarColor:   pickColor(v.ID),
			NotJoined:     v.Left,
			MemberCount:   v.ParticipantsCount,
			LastMessageAt: time.Now(),
		}
		if p, ok := v.Photo.(*tg.ChatPhoto); ok && p.PhotoID != 0 {
			dlg.AvatarPhotoID = p.PhotoID
			dlg.AvatarDCID = p.DCID
			dlg.AvatarFileKey = fmt.Sprintf("avatar_chat_%d_%d", v.ID, p.PhotoID)
			if c.cfg.Cache != nil {
				if cached, found := c.cfg.Cache.LookupMedia(dlg.AvatarFileKey); found {
					dlg.AvatarLocalPath = cached
				}
			}
		}
		return dlg

	case *tg.Channel:
		peer := domain.PeerKey{Type: domain.PeerChannel, ID: v.ID}
		c.rememberChannel(v)
		accessHash := v.AccessHash
		if v.Min || accessHash == 0 {
			accessHash = c.resolveAccessHash(peer)
		}
		dlg := &domain.Dialog{
			Peer:          peer,
			AccessHash:    accessHash,
			Title:         v.Title,
			Username:      v.Username,
			AvatarColor:   pickColor(v.ID),
			IsBroadcast:   v.Broadcast,
			IsMegagroup:   v.Megagroup || v.Gigagroup,
			JoinRequest:   v.JoinRequest,
			IsVerified:    v.Verified,
			MemberCount:   v.ParticipantsCount,
			LastMessageAt: time.Now(),
		}
		if !v.Min {
			dlg.NotJoined = v.Left
		}
		if p, ok := v.Photo.(*tg.ChatPhoto); ok && p.PhotoID != 0 {
			dlg.AvatarPhotoID = p.PhotoID
			dlg.AvatarDCID = p.DCID
			dlg.AvatarFileKey = fmt.Sprintf("avatar_channel_%d_%d", v.ID, p.PhotoID)
			if c.cfg.Cache != nil {
				if cached, found := c.cfg.Cache.LookupMedia(dlg.AvatarFileKey); found {
					dlg.AvatarLocalPath = cached
				}
			}
		}
		return dlg
	}
	return nil
}

func convertBotInfo(bi tg.BotInfo, username string) *domain.BotInfo {
	uid, _ := bi.GetUserID()
	desc, _ := bi.GetDescription()
	rawCmds, _ := bi.GetCommands()
	cmds := make([]domain.BotCommand, 0, len(rawCmds))
	for _, cmd := range rawCmds {
		name := strings.TrimPrefix(strings.TrimSpace(cmd.Command), "/")
		if name == "" {
			continue
		}
		cmds = append(cmds, domain.BotCommand{
			Command:     name,
			Description: cmd.Description,
		})
	}

	var menuBtn *domain.BotMenuButton
	if rawBtn, ok := bi.GetMenuButton(); ok && rawBtn != nil {
		switch b := rawBtn.(type) {
		case *tg.BotMenuButton:
			menuBtn = &domain.BotMenuButton{
				Kind: domain.BotMenuWebView,
				Text: b.Text,
				URL:  b.URL,
			}
		case *tg.BotMenuButtonCommands:
			menuBtn = &domain.BotMenuButton{Kind: domain.BotMenuCommands}
		default:
			menuBtn = &domain.BotMenuButton{Kind: domain.BotMenuDefault}
		}
	}

	return &domain.BotInfo{
		UserID:      uid,
		Username:    username,
		Description: desc,
		Commands:    cmds,
		MenuButton:  menuBtn,
	}
}

func aggregateBotInfos(bots []tg.BotInfo) *domain.BotInfo {
	seen := make(map[string]bool)
	var cmds []domain.BotCommand
	for _, bi := range bots {
		rawCmds, _ := bi.GetCommands()
		for _, cmd := range rawCmds {
			name := strings.TrimPrefix(strings.TrimSpace(cmd.Command), "/")
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			cmds = append(cmds, domain.BotCommand{
				Command:     name,
				Description: cmd.Description,
			})
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return &domain.BotInfo{
		Commands:   cmds,
		MenuButton: &domain.BotMenuButton{Kind: domain.BotMenuCommands},
	}
}

func convertButtonStyle(st tg.KeyboardButtonStyle, hasStyle bool) domain.KeyboardButtonStyle {
	if !hasStyle {
		return domain.BtnStyleDefault
	}
	switch {
	case st.BgDanger:
		return domain.BtnStyleDanger
	case st.BgSuccess:
		return domain.BtnStyleSuccess
	case st.BgPrimary:
		return domain.BtnStylePrimary
	default:
		return domain.BtnStyleDefault
	}
}

func convertReplyMarkup(raw tg.ReplyMarkupClass) *domain.ReplyMarkup {
	if raw == nil {
		return nil
	}
	switch rm := raw.(type) {
	case *tg.ReplyInlineMarkup:
		if len(rm.Rows) == 0 {
			return nil
		}
		rows := make([]domain.KeyboardRow, 0, len(rm.Rows))
		for _, r := range rm.Rows {
			row := make(domain.KeyboardRow, 0, len(r.Buttons))
			for _, b := range r.Buttons {
				st, hasSt := b.GetStyle()
				btn := domain.KeyboardButton{
					Text:  b.Text,
					Kind:  domain.BtnText,
					Style: convertButtonStyle(st, hasSt),
				}
				switch t := b.Type.(type) {
				case *tg.InlineButtonTypeURL:
					btn.Kind = domain.BtnURL
					btn.URL = t.URL
				case *tg.InlineButtonTypeURLAuth:
					btn.Kind = domain.BtnURL
					btn.URL = t.URL
				case *tg.InlineButtonTypeWebView:
					btn.Kind = domain.BtnWebView
					btn.URL = t.URL
				case *tg.InlineButtonTypeCallback:
					btn.Kind = domain.BtnCallback
					btn.RequiresPassword = t.RequiresPassword
					if t.Data != nil {
						btn.CallbackData = append([]byte{}, t.Data...)
					} else {
						btn.CallbackData = []byte{}
					}
				case *tg.InlineButtonTypeGame:
					btn.Kind = domain.BtnGame
				case *tg.InlineButtonTypeBuy:
					btn.Kind = domain.BtnBuy
				case *tg.InlineButtonTypeCopy:
					btn.Kind = domain.BtnCopy
					btn.CopyText = t.CopyText
				case *tg.InlineButtonTypeSwitchInline:
					btn.Kind = domain.BtnSwitchInline
					btn.SwitchQuery = t.Query
					btn.SwitchSamePeer = t.SamePeer
				case *tg.InlineButtonTypeUserProfile:
					btn.Kind = domain.BtnUserProfile
					btn.UserID = t.UserID
				case *tg.InlineButtonTypeDisabled:
					btn.Kind = domain.BtnDisabled
				}
				row = append(row, btn)
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return &domain.ReplyMarkup{
			Kind: domain.MarkupInline,
			Rows: rows,
		}

	case *tg.ReplyKeyboardMarkup:
		if len(rm.Rows) == 0 {
			return nil
		}
		rows := make([]domain.KeyboardRow, 0, len(rm.Rows))
		for _, r := range rm.Rows {
			row := make(domain.KeyboardRow, 0, len(r.Buttons))
			for _, b := range r.Buttons {
				st, hasSt := b.GetStyle()
				btn := domain.KeyboardButton{
					Text:  b.Text,
					Kind:  domain.BtnText,
					Style: convertButtonStyle(st, hasSt),
				}
				if wv, ok := b.Type.(*tg.ButtonTypeSimpleWebView); ok {
					btn.Kind = domain.BtnWebView
					btn.URL = wv.URL
				}
				row = append(row, btn)
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return nil
		}
		placeholder, _ := rm.GetPlaceholder()
		return &domain.ReplyMarkup{
			Kind:        domain.MarkupReply,
			Rows:        rows,
			Resize:      rm.Resize,
			SingleUse:   rm.SingleUse,
			Persistent:  rm.Persistent,
			Placeholder: placeholder,
		}

	case *tg.ReplyKeyboardHide:
		return &domain.ReplyMarkup{Kind: domain.MarkupHide}

	case *tg.ReplyKeyboardForceReply:
		placeholder, _ := rm.GetPlaceholder()
		return &domain.ReplyMarkup{
			Kind:        domain.MarkupForceReply,
			SingleUse:   rm.SingleUse,
			Placeholder: placeholder,
		}
	}
	return nil
}
