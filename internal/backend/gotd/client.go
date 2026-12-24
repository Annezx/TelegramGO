package gotd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/tg"
	xproxy "golang.org/x/net/proxy"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// NewFactory returns a backend.Factory backed by real gotd/td MTProto clients.
func NewFactory() backend.Factory {
	return func(cfg backend.Config) (backend.Backend, error) {
		return NewClient(cfg)
	}
}

// Client wraps a single account's gotd/td MTProto client and peer access-hash cache.
type Client struct {
	mu           sync.RWMutex
	cfg          backend.Config
	client       *telegram.Client
	api          *tg.Client
	dispatcher   tg.UpdateDispatcher
	qrSignal     qrlogin.LoggedIn
	onEvent      func(domain.Event)
	cancel       context.CancelFunc
	readyCh      chan struct{}
	connected    bool
	accessHashes map[domain.PeerKey]int64
	peerTitles   map[domain.PeerKey]string
	selfID       int64
}

// NewClient prepares a gotd/td MTProto client for one account without dialing until Connect is called.
func NewClient(cfg backend.Config) (*Client, error) {
	if !cfg.Credentials.Valid() {
		return nil, errors.New("缺少 Telegram API ID / API Hash，请先在设置或环境变量 TELEGRAM_API_ID / TELEGRAM_API_HASH 中配置")
	}

	c := &Client{
		cfg:          cfg,
		dispatcher:   tg.NewUpdateDispatcher(),
		accessHashes: make(map[domain.PeerKey]int64),
		peerTitles:   make(map[domain.PeerKey]string),
	}
	c.qrSignal = qrlogin.OnLoginToken(c.dispatcher)
	c.registerUpdateHandlers()

	opts := telegram.Options{
		SessionStorage: &sessionAdapter{store: cfg.SessionStore},
		UpdateHandler:  c.dispatcher,
		Device: telegram.DeviceConfig{
			DeviceModel:    "TelegramGO Desktop",
			SystemVersion:  "Pure Go / MyGo",
			AppVersion:     "0.1.0",
			SystemLangCode: "zh",
			LangCode:       "zh",
		},
	}

	if resolver, err := buildResolver(cfg.EffectiveProxy()); err != nil {
		return nil, err
	} else if resolver != nil {
		opts.Resolver = resolver
	}

	c.client = telegram.NewClient(cfg.Credentials.APIID, cfg.Credentials.APIHash, opts)
	return c, nil
}

// Connect establishes the MTProto session and blocks until ctx is canceled or Disconnect is called.
func (c *Client) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	runCtx, cancel := context.WithCancel(ctx)
	ready := make(chan struct{})

	c.mu.Lock()
	c.onEvent = onEvent
	c.cancel = cancel
	c.readyCh = ready
	c.mu.Unlock()

	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnecting})

	err := c.client.Run(runCtx, func(ctx context.Context) error {
		c.mu.Lock()
		c.api = c.client.API()
		c.connected = true
		close(ready)
		c.mu.Unlock()

		status, err := c.client.Auth().Status(ctx)
		if err != nil {
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnError, ErrorText: err.Error()})
			return err
		}

		if status.Authorized {
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSyncing})
			if status.User != nil {
				profile := userToProfile(c.cfg.Account.ID, status.User, c.cfg.Account.Proxy)
				c.mu.Lock()
				c.selfID = status.User.ID
				c.mu.Unlock()
				c.emit(domain.Event{Kind: domain.EventProfileUpdated, Profile: &profile})
			}
			if dialogs, derr := c.LoadDialogs(ctx, 50); derr == nil {
				c.emit(domain.Event{Kind: domain.EventDialogsSynced, Dialogs: dialogs})
			}
		}

		c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnected})
		<-ctx.Done()
		return ctx.Err()
	})

	c.mu.Lock()
	c.connected = false
	c.api = nil
	c.mu.Unlock()

	if errors.Is(err, context.Canceled) {
		c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSleeping})
		return nil
	}
	if err != nil {
		c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnError, ErrorText: err.Error()})
	}
	return err
}

// Disconnect cleanly stops this account's MTProto transport.
func (c *Client) Disconnect() error {
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (c *Client) waitReady(ctx context.Context) (*tg.Client, error) {
	c.mu.RLock()
	api := c.api
	ready := c.readyCh
	c.mu.RUnlock()
	if api != nil {
		return api, nil
	}
	if ready == nil {
		return nil, errors.New("MTProto 客户端尚未连接")
	}
	select {
	case <-ready:
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.api == nil {
			return nil, errors.New("MTProto 客户端已断开")
		}
		return c.api, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// SendCode triggers Telegram auth.sendCode for the provided phone number.
func (c *Client) SendCode(ctx context.Context, phone string) (domain.SentCodeInfo, error) {
	if _, err := c.waitReady(ctx); err != nil {
		return domain.SentCodeInfo{}, err
	}
	sent, err := c.client.Auth().SendCode(ctx, strings.TrimSpace(phone), auth.SendCodeOptions{})
	if err != nil {
		return domain.SentCodeInfo{}, err
	}
	switch s := sent.(type) {
	case *tg.AuthSentCode:
		codeLen := 6
		if sized, ok := s.Type.(interface{ GetLength() int }); ok && sized.GetLength() > 0 {
			codeLen = sized.GetLength()
		}
		return domain.SentCodeInfo{
			PhoneCodeHash: s.PhoneCodeHash,
			CodeLength:    codeLen,
			DeliveryHint:  describeSentCodeType(s.Type),
		}, nil
	default:
		return domain.SentCodeInfo{}, errors.New("账号已登录或不支持的验证码响应类型")
	}
}

func describeSentCodeType(t tg.AuthSentCodeTypeClass) string {
	switch v := t.(type) {
	case *tg.AuthSentCodeTypeApp:
		return "验证码已发送至你的 Telegram 客户端"
	case *tg.AuthSentCodeTypeSMS:
		return "短信验证码已发送至手机"
	case *tg.AuthSentCodeTypeEmailCode:
		if v.EmailPattern != "" {
			return "验证码已发送至邮箱 " + v.EmailPattern
		}
		return "验证码已发送至绑定邮箱"
	case *tg.AuthSentCodeTypeFragmentSMS:
		return "验证码已发送至 Fragment"
	case *tg.AuthSentCodeTypeCall:
		return "验证码将通过语音电话播报"
	default:
		return "验证码已发送"
	}
}

// SignInCode submits the verification code and detects 2FA password requirements.
func (c *Client) SignInCode(ctx context.Context, phone, phoneCodeHash, code string) (bool, string, *domain.AccountProfile, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return false, "", nil, err
	}
	res, err := c.client.Auth().SignIn(ctx, strings.TrimSpace(phone), strings.TrimSpace(code), phoneCodeHash)
	if errors.Is(err, auth.ErrPasswordAuthNeeded) {
		hint := ""
		if pwd, perr := api.AccountGetPassword(ctx); perr == nil {
			hint = pwd.Hint
		}
		return true, hint, nil, nil
	}
	if err != nil {
		return false, "", nil, err
	}
	profile := authToProfile(c.cfg.Account.ID, res, c.cfg.Account.Proxy)
	return false, "", &profile, nil
}

// SignInPassword verifies the Telegram 2FA SRP password.
func (c *Client) SignInPassword(ctx context.Context, password string) (*domain.AccountProfile, error) {
	if _, err := c.waitReady(ctx); err != nil {
		return nil, err
	}
	res, err := c.client.Auth().Password(ctx, password)
	if err != nil {
		return nil, err
	}
	profile := authToProfile(c.cfg.Account.ID, res, c.cfg.Account.Proxy)
	return &profile, nil
}

// StartQRLogin runs Telegram's QR login flow and refreshes tokens automatically.
func (c *Client) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (*domain.AccountProfile, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	qr := qrlogin.NewQR(api, c.cfg.Credentials.APIID, c.cfg.Credentials.APIHash, qrlogin.Options{})
	res, err := qr.Auth(ctx, c.qrSignal, func(ctx context.Context, token qrlogin.Token) error {
		if onToken != nil {
			onToken(token.URL(), token.Expires())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	profile := authToProfile(c.cfg.Account.ID, res, c.cfg.Account.Proxy)
	return &profile, nil
}

// LogOut revokes the server-side MTProto session and disconnects.
func (c *Client) LogOut(ctx context.Context) error {
	if api, err := c.waitReady(ctx); err == nil {
		_, _ = api.AuthLogOut(ctx)
	}
	return c.Disconnect()
}

// LoadDialogs fetches recent dialogs and caches peer access hashes for subsequent RPCs.
func (c *Client) LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	resp, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}

	var (
		rawDialogs  []tg.DialogClass
		rawMessages []tg.MessageClass
		rawUsers    []tg.UserClass
		rawChats    []tg.ChatClass
	)
	switch r := resp.(type) {
	case *tg.MessagesDialogs:
		rawDialogs, rawMessages, rawUsers, rawChats = r.Dialogs, r.Messages, r.Users, r.Chats
	case *tg.MessagesDialogsSlice:
		rawDialogs, rawMessages, rawUsers, rawChats = r.Dialogs, r.Messages, r.Users, r.Chats
	default:
		return nil, nil
	}

	users := make(map[int64]*tg.User, len(rawUsers))
	for _, u := range rawUsers {
		if user, ok := u.(*tg.User); ok {
			users[user.ID] = user
			c.rememberPeer(domain.PeerKey{Type: domain.PeerUser, ID: user.ID}, user.AccessHash, formatUserName(user))
		}
	}
	chats := make(map[int64]*tg.Chat)
	channels := make(map[int64]*tg.Channel)
	for _, ch := range rawChats {
		switch v := ch.(type) {
		case *tg.Chat:
			chats[v.ID] = v
			c.rememberPeer(domain.PeerKey{Type: domain.PeerChat, ID: v.ID}, 0, v.Title)
		case *tg.Channel:
			channels[v.ID] = v
			c.rememberPeer(domain.PeerKey{Type: domain.PeerChannel, ID: v.ID}, v.AccessHash, v.Title)
		}
	}

	msgByID := make(map[int]*tg.Message, len(rawMessages))
	for _, m := range rawMessages {
		if msg, ok := m.(*tg.Message); ok {
			msgByID[msg.ID] = msg
		}
	}

	var out []domain.Dialog
	pinnedIdx := 0
	for _, d := range rawDialogs {
		dlg, ok := d.(*tg.Dialog)
		if !ok {
			continue
		}
		peer := tgPeerToKey(dlg.Peer)
		if peer.IsZero() {
			continue
		}
		item := domain.Dialog{
			Peer:            peer,
			IsPinned:        dlg.Pinned,
			UnreadCount:     dlg.UnreadCount,
			ReadInboxMaxID:  int64(dlg.ReadInboxMaxID),
			ReadOutboxMaxID: int64(dlg.ReadOutboxMaxID),
			LastMessageID:   int64(dlg.TopMessage),
			AvatarColor:     pickColor(peer.ID),
		}
		if dlg.Pinned {
			pinnedIdx++
			item.PinnedOrder = pinnedIdx
		}
		switch peer.Type {
		case domain.PeerUser:
			if u, ok := users[peer.ID]; ok {
				item.AccessHash = u.AccessHash
				item.Title = formatUserName(u)
				item.Username = u.Username
				item.IsVerified = u.Verified
				if _, online := u.Status.(*tg.UserStatusOnline); online {
					item.IsOnline = true
				}
			}
		case domain.PeerChat:
			if ch, ok := chats[peer.ID]; ok {
				item.Title = ch.Title
				item.MemberCount = ch.ParticipantsCount
			}
		case domain.PeerChannel:
			if ch, ok := channels[peer.ID]; ok {
				item.AccessHash = ch.AccessHash
				item.Title = ch.Title
				item.Username = ch.Username
				item.IsVerified = ch.Verified
				item.MemberCount = ch.ParticipantsCount
			}
		}
		if item.Title == "" {
			item.Title = peer.String()
		}
		if top, ok := msgByID[dlg.TopMessage]; ok {
			item.LastMessageText = top.Message
			if item.LastMessageText == "" && top.Media != nil {
				item.LastMessageText = "[媒体消息]"
			}
			item.LastMessageAt = time.Unix(int64(top.Date), 0)
		}
		out = append(out, item)
	}
	return out, nil
}

// LoadHistory retrieves message history for a peer in chronological order.
func (c *Client) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 40
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	resp, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:     inputPeer,
		OffsetID: int(offsetID),
		Limit:    limit,
	})
	if err != nil {
		return nil, err
	}

	var (
		rawMessages []tg.MessageClass
		rawUsers    []tg.UserClass
	)
	switch r := resp.(type) {
	case *tg.MessagesMessages:
		rawMessages, rawUsers = r.Messages, r.Users
	case *tg.MessagesMessagesSlice:
		rawMessages, rawUsers = r.Messages, r.Users
	case *tg.MessagesChannelMessages:
		rawMessages, rawUsers = r.Messages, r.Users
	}

	names := make(map[int64]string, len(rawUsers))
	for _, u := range rawUsers {
		if user, ok := u.(*tg.User); ok {
			names[user.ID] = formatUserName(user)
			c.rememberPeer(domain.PeerKey{Type: domain.PeerUser, ID: user.ID}, user.AccessHash, names[user.ID])
		}
	}

	var out []domain.Message
	for _, m := range rawMessages {
		msg, ok := m.(*tg.Message)
		if !ok {
			continue
		}
		out = append(out, c.convertMessage(peer, msg, names))
	}
	slices.Reverse(out)
	return out, nil
}

// SendMessage sends a text message via MTProto messages.sendMessage.
func (c *Client) SendMessage(ctx context.Context, peer domain.PeerKey, text string, replyToID int64, randomID int64) (*domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	if randomID == 0 {
		randomID = time.Now().UnixNano()
	}
	req := &tg.MessagesSendMessageRequest{
		Peer:     inputPeer,
		Message:  text,
		RandomID: randomID,
	}
	if replyToID > 0 {
		req.ReplyTo = &tg.InputReplyToMessage{ReplyToMsgID: int(replyToID)}
	}
	updates, err := api.MessagesSendMessage(ctx, req)
	if err != nil {
		return nil, err
	}
	msgID := extractSentMessageID(updates)
	return &domain.Message{
		ID:         msgID,
		Peer:       peer,
		SenderID:   c.selfID,
		SenderName: c.cfg.Account.DisplayName(),
		Outgoing:   true,
		Date:       time.Now(),
		ReplyToID:  replyToID,
		Text:       text,
		Status:     domain.StatusSent,
		RandomID:   randomID,
	}, nil
}

// MarkRead notifies Telegram that messages up to maxID have been read.
func (c *Client) MarkRead(ctx context.Context, peer domain.PeerKey, maxID int64) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	if peer.Type == domain.PeerChannel {
		c.mu.RLock()
		hash := c.accessHashes[peer]
		c.mu.RUnlock()
		_, err = api.ChannelsReadHistory(ctx, &tg.ChannelsReadHistoryRequest{
			Channel: &tg.InputChannel{ChannelID: peer.ID, AccessHash: hash},
			MaxID:   int(maxID),
		})
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	_, err = api.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{
		Peer:  inputPeer,
		MaxID: int(maxID),
	})
	return err
}

func (c *Client) registerUpdateHandlers() {
	c.dispatcher.OnNewMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewMessage) error {
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, nil)
				c.emit(domain.Event{
					Kind:    domain.EventNewMessage,
					Peer:    peer,
					Message: &converted,
				})
			}
		}
		return nil
	})
	c.dispatcher.OnNewChannelMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewChannelMessage) error {
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, nil)
				c.emit(domain.Event{
					Kind:    domain.EventNewMessage,
					Peer:    peer,
					Message: &converted,
				})
			}
		}
		return nil
	})
}

func (c *Client) convertMessage(peer domain.PeerKey, msg *tg.Message, names map[int64]string) domain.Message {
	text := msg.Message
	if text == "" && msg.Media != nil {
		text = "[媒体消息]"
	}
	senderName := ""
	var senderID int64
	if msg.FromID != nil {
		fromKey := tgPeerToKey(msg.FromID)
		senderID = fromKey.ID
		if names != nil && names[senderID] != "" {
			senderName = names[senderID]
		} else {
			c.mu.RLock()
			senderName = c.peerTitles[fromKey]
			c.mu.RUnlock()
		}
	}
	if senderName == "" {
		c.mu.RLock()
		senderName = c.peerTitles[peer]
		c.mu.RUnlock()
	}
	var replyID int64
	if r, ok := msg.ReplyTo.(*tg.MessageReplyHeader); ok {
		replyID = int64(r.ReplyToMsgID)
	}
	return domain.Message{
		ID:         int64(msg.ID),
		Peer:       peer,
		SenderID:   senderID,
		SenderName: senderName,
		Outgoing:   msg.Out,
		Date:       time.Unix(int64(msg.Date), 0),
		ReplyToID:  replyID,
		Text:       text,
		Status:     domain.StatusSent,
	}
}

func (c *Client) rememberPeer(key domain.PeerKey, accessHash int64, title string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if accessHash != 0 {
		c.accessHashes[key] = accessHash
	}
	if title != "" {
		c.peerTitles[key] = title
	}
}

func (c *Client) toInputPeer(peer domain.PeerKey) (tg.InputPeerClass, error) {
	c.mu.RLock()
	hash := c.accessHashes[peer]
	c.mu.RUnlock()
	switch peer.Type {
	case domain.PeerUser:
		return &tg.InputPeerUser{UserID: peer.ID, AccessHash: hash}, nil
	case domain.PeerChat:
		return &tg.InputPeerChat{ChatID: peer.ID}, nil
	case domain.PeerChannel:
		return &tg.InputPeerChannel{ChannelID: peer.ID, AccessHash: hash}, nil
	default:
		return nil, fmt.Errorf("未知会话类型: %s", peer.Type)
	}
}

func (c *Client) emit(ev domain.Event) {
	c.mu.RLock()
	fn := c.onEvent
	ev.AccountID = c.cfg.Account.ID
	c.mu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

type sessionAdapter struct {
	store storage.SessionStore
}

func (s *sessionAdapter) LoadSession(ctx context.Context) ([]byte, error) {
	if s.store == nil {
		return nil, session.ErrNotFound
	}
	data, err := s.store.LoadSession(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	return data, err
}

func (s *sessionAdapter) StoreSession(ctx context.Context, data []byte) error {
	if s.store == nil {
		return nil
	}
	return s.store.StoreSession(ctx, data)
}

func buildResolver(cfg domain.ProxyConfig) (dcs.Resolver, error) {
	switch cfg.Type {
	case "", domain.ProxyNone:
		return nil, nil
	case domain.ProxySOCKS5:
		addr := cfg.Address()
		if addr == "" {
			return nil, errors.New("SOCKS5 代理地址或端口为空")
		}
		var proxyAuth *xproxy.Auth
		if cfg.Username != "" || cfg.Password != "" {
			proxyAuth = &xproxy.Auth{User: cfg.Username, Password: cfg.Password}
		}
		dialer, err := xproxy.SOCKS5("tcp", addr, proxyAuth, xproxy.Direct)
		if err != nil {
			return nil, err
		}
		return dcs.Plain(dcs.PlainOptions{
			Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
				if cd, ok := dialer.(xproxy.ContextDialer); ok {
					return cd.DialContext(ctx, network, target)
				}
				return dialer.Dial(network, target)
			},
		}), nil
	case domain.ProxyHTTP:
		addr := cfg.Address()
		if addr == "" {
			return nil, errors.New("HTTP 代理地址或端口为空")
		}
		return dcs.Plain(dcs.PlainOptions{
			Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
				return dialHTTPConnect(ctx, addr, target, cfg.Username, cfg.Password)
			},
		}), nil
	default:
		return dcs.Plain(dcs.PlainOptions{Rand: rand.Reader}), nil
	}
}

func dialHTTPConnect(ctx context.Context, proxyAddr, target, user, pass string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: target},
		Host:   target,
		Header: make(http.Header),
	}
	if user != "" || pass != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
		req.Header.Set("Proxy-Authorization", "Basic "+cred)
	}
	if err := req.Write(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("HTTP 代理 CONNECT 失败: %s", resp.Status)
	}
	return conn, nil
}

func tgPeerToKey(p tg.PeerClass) domain.PeerKey {
	switch v := p.(type) {
	case *tg.PeerUser:
		return domain.PeerKey{Type: domain.PeerUser, ID: v.UserID}
	case *tg.PeerChat:
		return domain.PeerKey{Type: domain.PeerChat, ID: v.ChatID}
	case *tg.PeerChannel:
		return domain.PeerKey{Type: domain.PeerChannel, ID: v.ChannelID}
	default:
		return domain.PeerKey{}
	}
}

func formatUserName(u *tg.User) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name != "" {
		return name
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	return fmt.Sprintf("User %d", u.ID)
}

func authToProfile(id domain.AccountID, res *tg.AuthAuthorization, proxyCfg domain.ProxyConfig) domain.AccountProfile {
	if res != nil {
		if u, ok := res.User.(*tg.User); ok {
			return userToProfile(id, u, proxyCfg)
		}
	}
	return domain.AccountProfile{
		ID:           id,
		FirstName:    "Telegram",
		AvatarColor:  "#2AABEE",
		LastActiveAt: time.Now(),
		Proxy:        proxyCfg,
		Connection:   domain.ConnConnected,
	}
}

func userToProfile(id domain.AccountID, u *tg.User, proxyCfg domain.ProxyConfig) domain.AccountProfile {
	return domain.AccountProfile{
		ID:           id,
		UserID:       u.ID,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Username:     u.Username,
		Phone:        u.Phone,
		AvatarColor:  pickColor(u.ID),
		LastActiveAt: time.Now(),
		Proxy:        proxyCfg,
		Connection:   domain.ConnConnected,
	}
}

func extractSentMessageID(u tg.UpdatesClass) int64 {
	switch v := u.(type) {
	case *tg.UpdateShortSentMessage:
		return int64(v.ID)
	case *tg.Updates:
		for _, upd := range v.Updates {
			if m, ok := upd.(*tg.UpdateMessageID); ok {
				return int64(m.ID)
			}
		}
	}
	return time.Now().Unix()
}

func pickColor(id int64) string {
	palette := []string{"#2AABEE", "#8B5CF6", "#10B981", "#F59E0B", "#EC4899", "#0EA5E9", "#14B8A6"}
	if id < 0 {
		id = -id
	}
	return palette[int(id)%len(palette)]
}
