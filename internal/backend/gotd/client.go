package gotd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/thumbnail"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	xproxy "golang.org/x/net/proxy"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/mediax"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const (
	mtprotoDialTimeout        = 15 * time.Second
	mtprotoKeepAlive          = 15 * time.Second
	mtprotoPingInterval       = 25 * time.Second
	mtprotoPingTimeout        = 10 * time.Second
	mtprotoExchangeTimeout    = 15 * time.Second
	mtprotoReadReqTimeout     = 20 * time.Second
	mtprotoWatchdogTick       = 20 * time.Second
	mtprotoActivePingEvery    = 45 * time.Second
	mtprotoStuckDisconnectMax = 35 * time.Second
	mtprotoSleepJumpThreshold = 30 * time.Second
)

// NewFactory returns a backend.Factory backed by real gotd/td MTProto clients.
func NewFactory() backend.Factory {
	return func(cfg backend.Config) (backend.Backend, error) {
		return NewClient(cfg)
	}
}

type peerAvatarMeta struct {
	PhotoID int64
	DCID    int
	FileKey string
	MinHash int64
}

type peerMsgRef struct {
	ChatPeer domain.PeerKey
	MsgID    int64
}

// Client wraps a single account's gotd/td MTProto client and peer access-hash cache.
// Because telegram.Client.Run is single-use, Connect constructs a fresh telegram.Client
// each time so account switches, network drops, proxy restarts, and sleep/wake cycles
// recover cleanly without restarting the application.
type Client struct {
	mu            sync.RWMutex
	cfg           backend.Config
	client        *telegram.Client
	api           *tg.Client
	dispatcher    tg.UpdateDispatcher
	qrSignal      qrlogin.LoggedIn
	onEvent       func(domain.Event)
	cancel        context.CancelFunc
	readyCh       chan struct{}
	readyClosed   bool
	connectErr    error
	connected     bool
	authorized    bool
	resyncing     bool
	accessHashes  map[domain.PeerKey]int64
	peerTitles    map[domain.PeerKey]string
	peerAvatars   map[domain.PeerKey]peerAvatarMeta
	peerMsgSource map[domain.PeerKey]peerMsgRef
	selfID        int64
}

// NewClient validates credentials and proxy configuration for one account without dialing until Connect is called.
func NewClient(cfg backend.Config) (*Client, error) {
	if !cfg.Credentials.Valid() {
		return nil, errors.New("缺少 Telegram API ID / API Hash，请先在设置或环境变量 TELEGRAM_API_ID / TELEGRAM_API_HASH 中配置")
	}
	if _, err := buildResolver(cfg.EffectiveProxy()); err != nil {
		return nil, err
	}

	c := &Client{
		cfg:           cfg,
		dispatcher:    tg.NewUpdateDispatcher(),
		readyCh:       make(chan struct{}),
		accessHashes:  make(map[domain.PeerKey]int64),
		peerTitles:    make(map[domain.PeerKey]string),
		peerAvatars:   make(map[domain.PeerKey]peerAvatarMeta),
		peerMsgSource: make(map[domain.PeerKey]peerMsgRef),
	}
	c.qrSignal = qrlogin.OnLoginToken(c.dispatcher)
	c.registerUpdateHandlers()
	return c, nil
}

func mtprotoReconnectBackoff() backoff.BackOff {
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 500 * time.Millisecond
	b.MaxInterval = 10 * time.Second
	b.MaxElapsedTime = 0
	return b
}

// requestTimeoutFor sets a bounded per-request deadline on safe read/sync RPCs so gotd/td
// detects half-dead connections and retries on a fresh socket, while leaving mutation/send RPCs
// at 0 so messages are never accidentally duplicated.
func requestTimeoutFor(input bin.Encoder) time.Duration {
	switch input.(type) {
	case *tg.MessagesGetDialogsRequest,
		*tg.MessagesGetHistoryRequest,
		*tg.MessagesGetMessagesRequest,
		*tg.ChannelsGetMessagesRequest,
		*tg.MessagesGetDialogFiltersRequest,
		*tg.UpdatesGetStateRequest,
		*tg.UpdatesGetDifferenceRequest,
		*tg.UploadGetFileRequest,
		*tg.UsersGetUsersRequest,
		*tg.UsersGetFullUserRequest,
		*tg.MessagesGetFullChatRequest,
		*tg.ChannelsGetFullChannelRequest,
		*tg.ContactsResolveUsernameRequest,
		*tg.MessagesCheckChatInviteRequest,
		*tg.AccountGetPasswordRequest,
		*tg.HelpGetConfigRequest:
		return mtprotoReadReqTimeout
	default:
		return 0
	}
}

func (c *Client) newTelegramClient(
	onState func(telegram.ConnectionStateEvent),
	onDead func(telegram.ConnDeadEvent),
) (*telegram.Client, error) {
	opts := telegram.Options{
		SessionStorage:         &sessionAdapter{store: c.cfg.SessionStore},
		UpdateHandler:          telegram.UpdateHandlerFunc(c.handleUpdates),
		DialTimeout:            mtprotoDialTimeout,
		ExchangeTimeout:        mtprotoExchangeTimeout,
		PingInterval:           mtprotoPingInterval,
		PingTimeout:            mtprotoPingTimeout,
		RequestTimeout:         requestTimeoutFor,
		ReconnectionBackoff:    mtprotoReconnectBackoff,
		OnConnectionStateEvent: onState,
		OnConnDead:             onDead,
		Device: telegram.DeviceConfig{
			DeviceModel:    "TelegramGO Desktop",
			SystemVersion:  "Pure Go / MyGo",
			AppVersion:     "1.0.8",
			SystemLangCode: "zh",
			LangCode:       "zh",
		},
	}

	resolver, err := buildResolver(c.cfg.EffectiveProxy())
	if err != nil {
		return nil, err
	}
	if resolver != nil {
		opts.Resolver = resolver
	}
	return telegram.NewClient(c.cfg.Credentials.APIID, c.cfg.Credentials.APIHash, opts), nil
}

// detectWallClockSleep reports whether OS sleep/hibernate/suspend occurred between watchdog ticks.
// It covers both POSIX systems where monotonic clocks pause during suspend (wallElapsed - monoElapsed >= threshold)
// and Windows S3/Modern Standby where QueryPerformanceCounter keeps ticking (monoElapsed >= tickInterval + threshold).
func detectWallClockSleep(lastWall, lastMono, now time.Time, tickInterval, threshold time.Duration) bool {
	if threshold <= 0 {
		threshold = mtprotoSleepJumpThreshold
	}
	if tickInterval <= 0 {
		tickInterval = mtprotoWatchdogTick
	}
	wallElapsed := now.Round(0).Sub(lastWall.Round(0))
	monoElapsed := now.Sub(lastMono)
	if wallElapsed-monoElapsed >= threshold {
		return true
	}
	return monoElapsed >= tickInterval+threshold
}

func (c *Client) markAuthorized(userID int64) {
	c.mu.Lock()
	c.authorized = true
	if userID != 0 {
		c.selfID = userID
	}
	c.mu.Unlock()
}

func (c *Client) isAuthorized() bool {
	c.mu.RLock()
	ok := c.authorized
	c.mu.RUnlock()
	return ok
}

// Connect establishes a fresh MTProto session, monitors live connection health and OS sleep/wake
// transitions, re-syncs dialogs/updates after any disconnect, and blocks until ctx is canceled,
// Disconnect is called, or a fatal/wedged connection triggers supervisor rebuild.
func (c *Client) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	c.mu.Lock()
	if c.readyCh == nil || c.readyClosed {
		c.readyCh = make(chan struct{})
		c.readyClosed = false
	}
	ready := c.readyCh
	c.connectErr = nil
	c.onEvent = onEvent
	c.cancel = cancel
	c.mu.Unlock()

	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnecting})

	stateCh := make(chan telegram.ConnectionState, 16)
	var (
		deadMu       sync.Mutex
		lastDeadText string
	)

	tgClient, err := c.newTelegramClient(
		func(ev telegram.ConnectionStateEvent) {
			select {
			case stateCh <- ev.State:
			default:
				// Drop oldest queued state to keep latest transition without ever blocking gotd.
				select {
				case <-stateCh:
				default:
				}
				select {
				case stateCh <- ev.State:
				default:
				}
			}
		},
		func(ev telegram.ConnDeadEvent) {
			if ev.Kind == telegram.ConnKindPrimary && ev.Err != nil {
				deadMu.Lock()
				lastDeadText = ev.Err.Error()
				deadMu.Unlock()
			}
		},
	)
	if err != nil {
		c.mu.Lock()
		c.connectErr = err
		if !c.readyClosed && c.readyCh == ready {
			close(ready)
			c.readyClosed = true
		}
		c.mu.Unlock()
		c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnError, ErrorText: err.Error()})
		return err
	}

	c.mu.Lock()
	c.client = tgClient
	c.mu.Unlock()

	err = tgClient.Run(runCtx, func(ctx context.Context) error {
		c.mu.Lock()
		c.client = tgClient
		c.api = tgClient.API()
		c.connected = true
		c.connectErr = nil
		if !c.readyClosed && c.readyCh == ready {
			close(ready)
			c.readyClosed = true
		}
		c.mu.Unlock()

		authCtx, authCancel := context.WithTimeout(ctx, 20*time.Second)
		status, err := tgClient.Auth().Status(authCtx)
		authCancel()
		if err != nil {
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnError, ErrorText: err.Error()})
			return err
		}

		if status.Authorized {
			var uid int64
			if status.User != nil {
				uid = status.User.ID
			}
			c.markAuthorized(uid)
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSyncing})
			if status.User != nil {
				c.rememberUser(status.User)
				profile := c.userToProfile(status.User)
				c.emit(domain.Event{Kind: domain.EventProfileUpdated, Profile: &profile})
			}
			c.syncAuthorizedSnapshot(ctx, tgClient.API())
		}

		c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnected})

		// Drain any initial connecting/ready events produced during startup before entering watchdog loop.
		for {
			select {
			case <-stateCh:
				continue
			default:
			}
			break
		}

		watchdog := time.NewTicker(mtprotoWatchdogTick)
		defer watchdog.Stop()

		lastWall := time.Now().Round(0)
		lastMono := time.Now()
		lastHealthyAt := time.Now()
		var disconnectedAt time.Time
		hadDisconnect := false
		consecutivePingFails := 0

		for {
			select {
			case <-ctx.Done():
				return ctx.Err()

			case st := <-stateCh:
				switch st {
				case telegram.ConnectionStateDisconnected:
					if disconnectedAt.IsZero() {
						disconnectedAt = time.Now()
					}
					hadDisconnect = true
					c.mu.Lock()
					c.connected = false
					c.mu.Unlock()
					deadMu.Lock()
					reason := lastDeadText
					deadMu.Unlock()
					msg := "MTProto 连接已断开，正在自动重连…"
					if reason != "" {
						msg = "MTProto 连接已断开，正在自动重连（" + reason + "）"
					}
					c.emit(domain.Event{
						Kind:       domain.EventConnectionChanged,
						Connection: domain.ConnConnecting,
						ErrorText:  msg,
					})

				case telegram.ConnectionStateReady:
					disconnectedAt = time.Time{}
					consecutivePingFails = 0
					lastHealthyAt = time.Now()
					c.mu.Lock()
					c.connected = true
					c.mu.Unlock()
					if hadDisconnect {
						hadDisconnect = false
						if c.isAuthorized() {
							c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSyncing})
							c.syncAuthorizedSnapshot(ctx, tgClient.API())
						}
						c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnected})
					}
				}

			case <-watchdog.C:
				now := time.Now()
				slept := detectWallClockSleep(lastWall, lastMono, now, mtprotoWatchdogTick, mtprotoSleepJumpThreshold)
				lastWall = now.Round(0)
				lastMono = now

				if slept {
					// OS woke from Sleep/Hibernate: immediately probe liveness and force a clean rebuild
					// if the old TCP socket or proxy tunnel died while suspended.
					pingCtx, pingCancel := context.WithTimeout(ctx, 8*time.Second)
					perr := tgClient.Ping(pingCtx)
					pingCancel()
					if perr != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						return fmt.Errorf("检测到系统休眠唤醒后连接失效，正在重建连接: %w", perr)
					}
					lastHealthyAt = time.Now()
					consecutivePingFails = 0
					if c.isAuthorized() {
						c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSyncing})
						c.syncAuthorizedSnapshot(ctx, tgClient.API())
						c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnected})
					}
					continue
				}

				// Escape hatch: if gotd stayed stuck disconnected/reconnecting continuously past threshold
				// (e.g. wedged socket, broken proxy, or stale salt), exit Run so supervisor creates a pristine client.
				if !disconnectedAt.IsZero() && time.Since(disconnectedAt) >= mtprotoStuckDisconnectMax {
					return errors.New("MTProto 重连超时，正在重建全新连接")
				}

				// Active idle keepalive probe: catches silent blackholed NAT/proxy connections.
				if disconnectedAt.IsZero() && time.Since(lastHealthyAt) >= mtprotoActivePingEvery {
					pingCtx, pingCancel := context.WithTimeout(ctx, mtprotoPingTimeout)
					perr := tgClient.Ping(pingCtx)
					pingCancel()
					if perr == nil {
						lastHealthyAt = time.Now()
						consecutivePingFails = 0
					} else if ctx.Err() == nil {
						consecutivePingFails++
						if consecutivePingFails >= 2 {
							return fmt.Errorf("MTProto 心跳连续超时，正在重建连接: %w", perr)
						}
					}
				}
			}
		}
	})

	c.mu.Lock()
	if c.client == tgClient {
		c.connected = false
		c.api = nil
		c.client = nil
	}
	if !c.readyClosed && c.readyCh == ready {
		if err != nil && !errors.Is(err, context.Canceled) {
			c.connectErr = err
		}
		close(ready)
		c.readyClosed = true
	}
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

func (c *Client) syncAuthorizedSnapshot(ctx context.Context, api *tg.Client) {
	if api == nil {
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	// Persist latest MTProto update state checkpoint into SQLite for offline gap recovery.
	if c.cfg.Cache != nil {
		if st, serr := api.UpdatesGetState(syncCtx); serr == nil {
			_ = c.cfg.Cache.SaveUpdateState("global", storage.UpdateState{
				PTS:  st.Pts,
				QTS:  st.Qts,
				Date: st.Date,
				Seq:  st.Seq,
			})
		}
	}
	if dialogs, derr := c.LoadDialogs(syncCtx, 50); derr == nil {
		c.emit(domain.Event{Kind: domain.EventDialogsSynced, Dialogs: dialogs})
	}
	if filters, ferr := c.LoadDialogFilters(syncCtx); ferr == nil && len(filters) > 0 {
		c.emit(domain.Event{Kind: domain.EventDialogFiltersSynced, DialogFilters: filters})
	}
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

func (c *Client) waitReadyClient(ctx context.Context) (*telegram.Client, *tg.Client, error) {
	c.mu.RLock()
	cli := c.client
	api := c.api
	ready := c.readyCh
	c.mu.RUnlock()
	if cli != nil && api != nil {
		return cli, api, nil
	}
	if ready == nil {
		return nil, nil, errors.New("MTProto 客户端尚未连接")
	}
	select {
	case <-ready:
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.client != nil && c.api != nil {
			return c.client, c.api, nil
		}
		if c.connectErr != nil {
			return nil, nil, fmt.Errorf("MTProto 连接失败: %w", c.connectErr)
		}
		return nil, nil, errors.New("MTProto 客户端已断开，正在重连")
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

func (c *Client) waitReady(ctx context.Context) (*tg.Client, error) {
	_, api, err := c.waitReadyClient(ctx)
	return api, err
}

// SendCode triggers Telegram auth.sendCode for the provided phone number.
func (c *Client) SendCode(ctx context.Context, phone string) (domain.SentCodeInfo, error) {
	cli, _, err := c.waitReadyClient(ctx)
	if err != nil {
		return domain.SentCodeInfo{}, err
	}
	sent, err := cli.Auth().SendCode(ctx, strings.TrimSpace(phone), auth.SendCodeOptions{})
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
	cli, api, err := c.waitReadyClient(ctx)
	if err != nil {
		return false, "", nil, err
	}
	res, err := cli.Auth().SignIn(ctx, strings.TrimSpace(phone), strings.TrimSpace(code), phoneCodeHash)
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
	profile := c.authToProfile(res)
	c.markAuthorizedFromAuth(res)
	return false, "", &profile, nil
}

// SignInPassword verifies the Telegram 2FA SRP password.
func (c *Client) SignInPassword(ctx context.Context, password string) (*domain.AccountProfile, error) {
	cli, _, err := c.waitReadyClient(ctx)
	if err != nil {
		return nil, err
	}
	res, err := cli.Auth().Password(ctx, password)
	if err != nil {
		return nil, err
	}
	profile := c.authToProfile(res)
	c.markAuthorizedFromAuth(res)
	return &profile, nil
}

// StartQRLogin runs Telegram's QR login flow, handling cross-DC migration, token refresh, and 2FA password challenges.
func (c *Client) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (bool, string, *domain.AccountProfile, error) {
	cli, api, err := c.waitReadyClient(ctx)
	if err != nil {
		return false, "", nil, err
	}
	qr := qrlogin.NewQR(api, c.cfg.Credentials.APIID, c.cfg.Credentials.APIHash, qrlogin.Options{
		Migrate: cli.MigrateTo,
	})
	res, err := qr.Auth(ctx, c.qrSignal, func(ctx context.Context, token qrlogin.Token) error {
		if onToken != nil {
			onToken(token.URL(), token.Expires())
		}
		return nil
	})
	if err != nil {
		if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
			hint := ""
			if pwd, perr := api.AccountGetPassword(ctx); perr == nil {
				hint = pwd.Hint
			}
			return true, hint, nil, nil
		}
		return false, "", nil, err
	}
	profile := c.authToProfile(res)
	c.markAuthorizedFromAuth(res)
	return false, "", &profile, nil
}

func (c *Client) markAuthorizedFromAuth(res *tg.AuthAuthorization) {
	var uid int64
	if res != nil {
		if u, ok := res.User.(*tg.User); ok {
			uid = u.ID
		}
	}
	c.markAuthorized(uid)
}

// LogOut revokes the server-side MTProto session and disconnects.
func (c *Client) LogOut(ctx context.Context) error {
	if api, err := c.waitReady(ctx); err == nil {
		_, _ = api.AuthLogOut(ctx)
	}
	c.mu.Lock()
	c.authorized = false
	c.selfID = 0
	c.mu.Unlock()
	return c.Disconnect()
}

// LoadDialogs fetches recent main and archived dialogs and caches peer access hashes for subsequent RPCs.
func (c *Client) LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}

	mainDialogs, err := c.loadDialogsByFolder(ctx, api, domain.PeerFolderMain, limit)
	if err != nil {
		return nil, err
	}
	seen := make(map[domain.PeerKey]bool, len(mainDialogs))
	out := make([]domain.Dialog, 0, len(mainDialogs)+16)
	for _, d := range mainDialogs {
		seen[d.Peer] = true
		out = append(out, d)
	}

	// Also fetch archived dialogs (folder_id=1) best-effort so "已归档聊天" is immediately populated.
	archiveLimit := min(limit, 50)
	if archived, aerr := c.loadDialogsByFolder(ctx, api, domain.PeerFolderArchive, archiveLimit); aerr == nil {
		for _, d := range archived {
			if seen[d.Peer] {
				continue
			}
			d.FolderID = domain.PeerFolderArchive
			seen[d.Peer] = true
			out = append(out, d)
		}
	}
	return out, nil
}

func (c *Client) loadDialogsByFolder(ctx context.Context, api *tg.Client, folderID int, limit int) ([]domain.Dialog, error) {
	req := &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      limit,
	}
	req.SetFolderID(folderID)
	resp, err := api.MessagesGetDialogs(ctx, req)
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
			c.rememberUser(user)
		}
	}
	chats := make(map[int64]*tg.Chat)
	channels := make(map[int64]*tg.Channel)
	for _, ch := range rawChats {
		switch v := ch.(type) {
		case *tg.Chat:
			chats[v.ID] = v
			c.rememberChat(v)
		case *tg.Channel:
			channels[v.ID] = v
			c.rememberChannel(v)
		}
	}

	msgByID := make(map[int]*tg.Message, len(rawMessages))
	for _, m := range rawMessages {
		if msg, ok := m.(*tg.Message); ok {
			msgByID[msg.ID] = msg
		}
	}

	nowUnix := int(time.Now().Unix())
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
		muted := dlg.NotifySettings.Silent
		if muteUntil, ok := dlg.NotifySettings.GetMuteUntil(); ok && muteUntil > nowUnix {
			muted = true
		}
		itemFolderID := folderID
		if fid, ok := dlg.GetFolderID(); ok {
			itemFolderID = fid
		}
		item := domain.Dialog{
			Peer:            peer,
			FolderID:        itemFolderID,
			IsMuted:         muted,
			IsPinned:        dlg.Pinned,
			UnreadCount:     dlg.UnreadCount,
			UnreadMark:      dlg.UnreadMark,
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
				if !u.Min && u.AccessHash != 0 {
					item.AccessHash = u.AccessHash
				} else {
					item.AccessHash = c.resolveAccessHash(peer)
				}
				item.Title = formatUserName(u)
				item.Username = u.Username
				item.IsBot = u.Bot
				item.IsVerified = u.Verified
				if _, online := u.Status.(*tg.UserStatusOnline); online {
					item.IsOnline = true
				}
				if p, ok := u.Photo.(*tg.UserProfilePhoto); ok && p.PhotoID != 0 {
					item.AvatarPhotoID = p.PhotoID
					item.AvatarDCID = p.DCID
					item.AvatarFileKey = fmt.Sprintf("avatar_user_%d_%d", u.ID, p.PhotoID)
				}
			}
		case domain.PeerChat:
			if ch, ok := chats[peer.ID]; ok {
				item.Title = ch.Title
				item.MemberCount = ch.ParticipantsCount
				item.NotJoined = ch.Left
				if p, ok := ch.Photo.(*tg.ChatPhoto); ok && p.PhotoID != 0 {
					item.AvatarPhotoID = p.PhotoID
					item.AvatarDCID = p.DCID
					item.AvatarFileKey = fmt.Sprintf("avatar_chat_%d_%d", ch.ID, p.PhotoID)
				}
			}
		case domain.PeerChannel:
			if ch, ok := channels[peer.ID]; ok {
				if !ch.Min && ch.AccessHash != 0 {
					item.AccessHash = ch.AccessHash
				} else {
					item.AccessHash = c.resolveAccessHash(peer)
				}
				item.Title = ch.Title
				item.Username = ch.Username
				item.IsVerified = ch.Verified
				item.IsBroadcast = ch.Broadcast
				item.IsMegagroup = ch.Megagroup || ch.Gigagroup
				item.JoinRequest = ch.JoinRequest
				if !ch.Min {
					item.NotJoined = ch.Left
				}
				item.MemberCount = ch.ParticipantsCount
				if p, ok := ch.Photo.(*tg.ChatPhoto); ok && p.PhotoID != 0 {
					item.AvatarPhotoID = p.PhotoID
					item.AvatarDCID = p.DCID
					item.AvatarFileKey = fmt.Sprintf("avatar_channel_%d_%d", ch.ID, p.PhotoID)
				}
			}
		}
		if item.AvatarFileKey != "" && c.cfg.Cache != nil {
			if cachedAvatar, ok := c.cfg.Cache.LookupMedia(item.AvatarFileKey); ok {
				item.AvatarLocalPath = cachedAvatar
			}
		}
		if item.Title == "" {
			item.Title = peer.String()
		}
		if top, ok := msgByID[dlg.TopMessage]; ok {
			item.LastMessageText = summarizeMessage(top)
			item.LastMessageAt = time.Unix(int64(top.Date), 0)
		}
		out = append(out, item)
	}
	return out, nil
}

// LoadHistory retrieves message history for a peer in chronological order.
func (c *Client) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	return c.LoadHistoryWithOffset(ctx, peer, offsetID, 0, limit)
}

// LoadHistoryWithOffset retrieves message history using MTProto OffsetID + AddOffset semantics in chronological order.
func (c *Client) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 40
	}
	if (peer.Type == domain.PeerChannel || peer.Type == domain.PeerUser) && c.resolveAccessHash(peer) == 0 {
		_, _ = c.recoverPeerAccessHash(ctx, api, peer, 0)
	}
	failedHash := c.resolveAccessHash(peer)
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	resp, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:      inputPeer,
		OffsetID:  int(offsetID),
		AddOffset: addOffset,
		Limit:     limit,
	})
	if err != nil && isPeerAccessHashError(err) && (peer.Type == domain.PeerChannel || peer.Type == domain.PeerUser) {
		if _, ok := c.recoverPeerAccessHash(ctx, api, peer, failedHash); ok {
			if retryPeer, perr := c.toInputPeer(peer); perr == nil {
				resp, err = api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
					Peer:      retryPeer,
					OffsetID:  int(offsetID),
					AddOffset: addOffset,
					Limit:     limit,
				})
			}
		}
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

// EditMessage edits an existing message's text via MTProto messages.editMessage.
func (c *Client) EditMessage(ctx context.Context, peer domain.PeerKey, msgID int64, text string) (*domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesEditMessageRequest{
		Peer: inputPeer,
		ID:   int(msgID),
	}
	req.SetMessage(text)
	if _, err := api.MessagesEditMessage(ctx, req); err != nil {
		return nil, err
	}
	return &domain.Message{
		ID:       msgID,
		Peer:     peer,
		Outgoing: true,
		EditDate: time.Now(),
		Text:     text,
		Status:   domain.StatusSent,
	}, nil
}

// DeleteMessages deletes one or more messages in a chat or channel.
func (c *Client) DeleteMessages(ctx context.Context, peer domain.PeerKey, msgIDs []int64, revoke bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	ids := make([]int, 0, len(msgIDs))
	for _, id := range msgIDs {
		if id > 0 {
			ids = append(ids, int(id))
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if peer.Type == domain.PeerChannel {
		hash := c.resolveAccessHash(peer)
		_, err = api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: peer.ID, AccessHash: hash},
			ID:      ids,
		})
		return err
	}
	_, err = api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
		Revoke: revoke,
		ID:     ids,
	})
	return err
}

type uploadProgressAdapter struct {
	fn func(float64)
}

func (p uploadProgressAdapter) Chunk(_ context.Context, st uploader.ProgressState) error {
	if p.fn != nil && st.Total > 0 {
		p.fn(float64(st.Uploaded) / float64(st.Total))
	}
	return nil
}

// SendMedia uploads a local image or document using gotd's chunked uploader and sends it via messages.sendMedia.
func (c *Client) SendMedia(ctx context.Context, peer domain.PeerKey, filePath string, caption string, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if randomID == 0 {
		randomID = time.Now().UnixNano()
	}

	u := uploader.NewUploader(api).WithProgress(uploadProgressAdapter{fn: onProgress})
	uploaded, err := u.FromPath(ctx, filePath)
	if err != nil {
		return nil, err
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	baseName := filepath.Base(filePath)
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	var (
		mediaReq   tg.InputMediaClass
		mediaKind  domain.MediaKind
		isDoc      bool
		isAnimated bool
	)
	switch {
	case isStaticImageExt(ext):
		mediaKind = domain.MediaPhoto
		mediaReq = &tg.InputMediaUploadedPhoto{File: uploaded}
	case ext == ".gif":
		mediaKind = domain.MediaVideo
		isDoc = true
		isAnimated = true
		mediaReq = &tg.InputMediaUploadedDocument{
			File:     uploaded,
			MimeType: "image/gif",
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: baseName},
				&tg.DocumentAttributeAnimated{},
			},
		}
	case isVideoExt(ext):
		mediaKind = domain.MediaVideo
		isDoc = true
		mediaReq = &tg.InputMediaUploadedDocument{
			File:     uploaded,
			MimeType: mimeType,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: baseName},
				&tg.DocumentAttributeVideo{SupportsStreaming: true},
			},
		}
	default:
		mediaKind = domain.MediaDocument
		isDoc = true
		mediaReq = &tg.InputMediaUploadedDocument{
			File:     uploaded,
			MimeType: mimeType,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: baseName},
			},
		}
	}

	req := &tg.MessagesSendMediaRequest{
		Peer:     inputPeer,
		Media:    mediaReq,
		Message:  caption,
		RandomID: randomID,
	}
	if replyToID > 0 {
		req.ReplyTo = &tg.InputReplyToMessage{ReplyToMsgID: int(replyToID)}
	}
	updates, err := api.MessagesSendMedia(ctx, req)
	if err != nil {
		return nil, err
	}
	if onProgress != nil {
		onProgress(1)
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
		Text:       caption,
		Status:     domain.StatusSent,
		RandomID:   randomID,
		Media: &domain.MediaAttachment{
			Kind:       mediaKind,
			IsDocument: isDoc,
			Animated:   isAnimated,
			FileKey:    fmt.Sprintf("local_%d_%s", msgID, baseName),
			FileName:   baseName,
			MimeType:   mimeType,
			SizeBytes:  stat.Size(),
			LocalPath:  filePath,
			Caption:    caption,
			Progress:   1,
		},
	}, nil
}

// SendVoice uploads an Ogg Opus voice note with Telegram's DocumentAttributeAudio{Voice: true, Waveform}.
func (c *Client) SendVoice(ctx context.Context, peer domain.PeerKey, filePath string, durationSec float64, waveform []byte, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return nil, err
	}
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if randomID == 0 {
		randomID = time.Now().UnixNano()
	}

	u := uploader.NewUploader(api).WithProgress(uploadProgressAdapter{fn: onProgress})
	uploaded, err := u.FromPath(ctx, filePath)
	if err != nil {
		return nil, err
	}

	baseName := filepath.Base(filePath)
	durInt := int(math.Round(durationSec))
	if durInt < 1 {
		durInt = 1
	}
	audioAttr := &tg.DocumentAttributeAudio{
		Voice:    true,
		Duration: durInt,
	}
	if len(waveform) > 0 {
		audioAttr.SetWaveform(waveform)
	}
	audioAttr.SetFlags()

	req := &tg.MessagesSendMediaRequest{
		Peer: inputPeer,
		Media: &tg.InputMediaUploadedDocument{
			File:     uploaded,
			MimeType: "audio/ogg",
			Attributes: []tg.DocumentAttributeClass{
				audioAttr,
				&tg.DocumentAttributeFilename{FileName: baseName},
			},
		},
		RandomID: randomID,
	}
	if replyToID > 0 {
		req.ReplyTo = &tg.InputReplyToMessage{ReplyToMsgID: int(replyToID)}
	}
	updates, err := api.MessagesSendMedia(ctx, req)
	if err != nil {
		return nil, err
	}
	if onProgress != nil {
		onProgress(1)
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
		Status:     domain.StatusSent,
		RandomID:   randomID,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaVoice,
			IsDocument: true,
			FileKey:    fmt.Sprintf("voice_%d_%s", msgID, baseName),
			FileName:   baseName,
			MimeType:   "audio/ogg",
			SizeBytes:  stat.Size(),
			Duration:   durationSec,
			Waveform:   append([]byte(nil), waveform...),
			LocalPath:  filePath,
			Progress:   1,
		},
	}, nil
}

func mediaInputLocation(media domain.MediaAttachment) (tg.InputFileLocationClass, error) {
	if media.Kind == domain.MediaPhoto && !media.IsDocument {
		if media.FileID == 0 {
			return nil, errors.New("缺少照片定位信息")
		}
		return &tg.InputPhotoFileLocation{
			ID:            media.FileID,
			AccessHash:    media.AccessHash,
			FileReference: media.FileReference,
			ThumbSize:     media.ThumbSize,
		}, nil
	}
	if media.FileID == 0 {
		return nil, errors.New("缺少文件定位信息")
	}
	return &tg.InputDocumentFileLocation{
		ID:            media.FileID,
		AccessHash:    media.AccessHash,
		FileReference: media.FileReference,
	}, nil
}

// DownloadMedia streams a photo, video, or document from Telegram to destPath using gotd's FileDC downloader.
func (c *Client) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	loc, err := mediaInputLocation(media)
	if err != nil {
		return "", err
	}
	return c.downloadLocation(ctx, loc, media.DCID, media.SizeBytes, destPath, onProgress)
}

// ReadMediaChunk reads a single 4 KiB-aligned chunk via MTProto upload.getFile (Precise=true)
// using gotd's pooled FileDC invoker with automatic FILE_MIGRATE redirection, enabling
// progressive "download-while-playing" video streaming and instant timeline seeking.
func (c *Client) ReadMediaChunk(ctx context.Context, media domain.MediaAttachment, offset int64, limit int) ([]byte, error) {
	if offset < 0 || limit <= 0 {
		return nil, errors.New("无效的媒体分片范围")
	}
	loc, err := mediaInputLocation(media)
	if err != nil {
		return nil, err
	}
	api, err := c.fileAPI(ctx, media.DCID)
	if err != nil {
		return nil, err
	}
	const (
		partAlign  = 4 * 1024
		partWindow = 1024 * 1024
	)
	l := int64(limit)
	needPrecise := offset%partAlign != 0 ||
		l%partAlign != 0 ||
		partWindow%l != 0 ||
		offset/partWindow != (offset+l-1)/partWindow
	req := &tg.UploadGetFileRequest{
		Precise:  needPrecise,
		Location: loc,
		Offset:   offset,
		Limit:    limit,
	}
	res, err := api.UploadGetFile(ctx, req)
	if err != nil {
		if rpcErr, ok := tgerr.AsType(err, "FILE_MIGRATE"); ok && rpcErr.Argument > 0 {
			if cli, _, cerr := c.waitReadyClient(ctx); cerr == nil && cli != nil {
				if inv, dcErr := cli.FileDC(ctx, rpcErr.Argument); dcErr == nil && inv != nil {
					res, err = tg.NewClient(inv).UploadGetFile(ctx, req)
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
	switch f := res.(type) {
	case *tg.UploadFile:
		return f.Bytes, nil
	case *tg.UploadFileCDNRedirect:
		return nil, errors.New("暂不支持 CDN 重定向分片流，回退为完整下载")
	default:
		return nil, errors.New("未知的 upload.getFile 响应类型")
	}
}

// DownloadThumbnail downloads a lightweight preview frame (e.g., video poster thumbnail) from Telegram.
func (c *Client) DownloadThumbnail(ctx context.Context, media domain.MediaAttachment, destPath string) (string, error) {
	if media.ThumbSize == "" || media.FileID == 0 {
		return "", errors.New("缺少缩略图定位信息")
	}
	var loc tg.InputFileLocationClass
	if media.IsDocument || media.Kind != domain.MediaPhoto {
		loc = &tg.InputDocumentFileLocation{
			ID:            media.FileID,
			AccessHash:    media.AccessHash,
			FileReference: media.FileReference,
			ThumbSize:     media.ThumbSize,
		}
	} else {
		loc = &tg.InputPhotoFileLocation{
			ID:            media.FileID,
			AccessHash:    media.AccessHash,
			FileReference: media.FileReference,
			ThumbSize:     media.ThumbSize,
		}
	}
	return c.downloadLocation(ctx, loc, media.DCID, 0, destPath, nil)
}

// avatarInputPeers returns ordered InputPeer candidates for downloading a peer's profile photo,
// handling self, full access hashes, Min users/channels via InputPeer*FromMessage, and Min access hashes.
func (c *Client) avatarInputPeers(peer domain.PeerKey) ([]tg.InputPeerClass, error) {
	c.mu.RLock()
	selfID := c.selfID
	meta := c.peerAvatars[peer]
	src, hasSrc := c.peerMsgSource[peer]
	c.mu.RUnlock()

	if peer.Type == domain.PeerUser && selfID != 0 && peer.ID == selfID {
		return []tg.InputPeerClass{&tg.InputPeerSelf{}}, nil
	}

	var candidates []tg.InputPeerClass
	fullHash := c.resolveAccessHash(peer)

	switch peer.Type {
	case domain.PeerChat:
		candidates = append(candidates, &tg.InputPeerChat{ChatID: peer.ID})
	case domain.PeerUser:
		if fullHash != 0 {
			candidates = append(candidates, &tg.InputPeerUser{UserID: peer.ID, AccessHash: fullHash})
		}
		if hasSrc && src.MsgID > 0 && !src.ChatPeer.IsZero() {
			if chatInput, err := c.toInputPeer(src.ChatPeer); err == nil {
				candidates = append(candidates, &tg.InputPeerUserFromMessage{
					Peer:   chatInput,
					MsgID:  int(src.MsgID),
					UserID: peer.ID,
				})
			}
		}
		if meta.MinHash != 0 && meta.MinHash != fullHash {
			candidates = append(candidates, &tg.InputPeerUser{UserID: peer.ID, AccessHash: meta.MinHash})
		}
		if len(candidates) == 0 {
			candidates = append(candidates, &tg.InputPeerUser{UserID: peer.ID, AccessHash: 0})
		}
	case domain.PeerChannel:
		if fullHash != 0 {
			candidates = append(candidates, &tg.InputPeerChannel{ChannelID: peer.ID, AccessHash: fullHash})
		}
		if hasSrc && src.MsgID > 0 && !src.ChatPeer.IsZero() {
			if chatInput, err := c.toInputPeer(src.ChatPeer); err == nil {
				candidates = append(candidates, &tg.InputPeerChannelFromMessage{
					Peer:      chatInput,
					MsgID:     int(src.MsgID),
					ChannelID: peer.ID,
				})
			}
		}
		if meta.MinHash != 0 && meta.MinHash != fullHash {
			candidates = append(candidates, &tg.InputPeerChannel{ChannelID: peer.ID, AccessHash: meta.MinHash})
		}
		if len(candidates) == 0 {
			candidates = append(candidates, &tg.InputPeerChannel{ChannelID: peer.ID, AccessHash: 0})
		}
	default:
		return nil, fmt.Errorf("未知会话类型: %s", peer.Type)
	}
	return candidates, nil
}

// DownloadPeerAvatar downloads a peer's profile photo (user, group, or channel) using FileDC cross-DC support.
func (c *Client) DownloadPeerAvatar(ctx context.Context, peer domain.PeerKey, photoID int64, dcID int, destPath string) (string, error) {
	if peer.IsZero() || photoID == 0 {
		return "", errors.New("缺少头像定位信息")
	}
	candidates, err := c.avatarInputPeers(peer)
	if err != nil {
		return "", err
	}
	var lastErr error
	for _, inputPeer := range candidates {
		loc := &tg.InputPeerPhotoFileLocation{
			Peer:    inputPeer,
			PhotoID: photoID,
			Big:     false,
		}
		path, derr := c.downloadLocation(ctx, loc, dcID, 0, destPath, nil)
		if derr == nil {
			return path, nil
		}
		lastErr = derr
		if ctx.Err() != nil {
			break
		}
	}
	return "", lastErr
}

func (c *Client) fileAPI(ctx context.Context, dcID int) (*tg.Client, error) {
	cli, baseAPI, err := c.waitReadyClient(ctx)
	if err != nil {
		return nil, err
	}
	if dcID > 0 && cli != nil {
		if inv, dcErr := cli.FileDC(ctx, dcID); dcErr == nil && inv != nil {
			return tg.NewClient(inv), nil
		}
	}
	return baseAPI, nil
}

func (c *Client) downloadLocation(ctx context.Context, loc tg.InputFileLocationClass, dcID int, sizeBytes int64, destPath string, onProgress func(float64)) (string, error) {
	api, err := c.fileAPI(ctx, dcID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}
	tmpPath := destPath + ".part"

	runDownload := func(targetAPI *tg.Client) error {
		builder := downloader.NewDownloader().Download(targetAPI, loc)
		if sizeBytes > 0 {
			builder = builder.WithSize(sizeBytes)
		}
		if onProgress != nil {
			builder = builder.WithProgress(func(done, total int64) {
				denom := total
				if denom <= 0 {
					denom = sizeBytes
				}
				if denom > 0 {
					p := float64(done) / float64(denom)
					if p > 1 {
						p = 1
					}
					onProgress(p)
				}
			})
		}
		_, derr := builder.ToPath(ctx, tmpPath)
		return derr
	}

	if err := runDownload(api); err != nil {
		// Handle FILE_MIGRATE_X automatically if the initial DC didn't match.
		if rpcErr, ok := tgerr.AsType(err, "FILE_MIGRATE"); ok && rpcErr.Argument > 0 {
			if cli, _, cerr := c.waitReadyClient(ctx); cerr == nil && cli != nil {
				if inv, dcErr := cli.FileDC(ctx, rpcErr.Argument); dcErr == nil && inv != nil {
					err = runDownload(tg.NewClient(inv))
				}
			}
		}
		if err != nil {
			_ = os.Remove(tmpPath)
			return "", err
		}
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if onProgress != nil {
		onProgress(1)
	}
	return destPath, nil
}

// MarkRead notifies Telegram that messages up to maxID have been read.
func (c *Client) MarkRead(ctx context.Context, peer domain.PeerKey, maxID int64) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	if peer.Type == domain.PeerChannel {
		hash := c.resolveAccessHash(peer)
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

func (c *Client) rememberEntities(e tg.Entities) map[int64]string {
	var names map[int64]string
	if len(e.Users) > 0 {
		names = make(map[int64]string, len(e.Users))
		for _, u := range e.Users {
			if u == nil {
				continue
			}
			names[u.ID] = c.rememberUser(u)
		}
	}
	for _, ch := range e.Chats {
		if ch != nil {
			c.rememberChat(ch)
		}
	}
	for _, ch := range e.Channels {
		if ch != nil {
			c.rememberChannel(ch)
		}
	}
	return names
}

// handleUpdates wraps tg.UpdateDispatcher so short DM/group messages (such as plain-text bot replies)
// and UpdatesTooLong gap signals are processed instead of silently dropped by UpdateDispatcher.Handle.
func (c *Client) handleUpdates(ctx context.Context, updates tg.UpdatesClass) error {
	switch u := updates.(type) {
	case *tg.UpdateShortMessage:
		if u == nil || u.UserID == 0 {
			return nil
		}
		peer := domain.PeerKey{Type: domain.PeerUser, ID: u.UserID}
		senderPeer := peer
		senderID := u.UserID
		senderName := ""
		c.mu.RLock()
		if u.Out {
			senderID = c.selfID
			if c.selfID != 0 {
				senderPeer = domain.PeerKey{Type: domain.PeerUser, ID: c.selfID}
			}
			senderName = "我"
		} else {
			senderName = c.peerTitles[peer]
		}
		avatarMeta := c.peerAvatars[senderPeer]
		c.mu.RUnlock()
		senderAvatarLocal := ""
		if avatarMeta.FileKey != "" && c.cfg.Cache != nil {
			if cached, ok := c.cfg.Cache.LookupMedia(avatarMeta.FileKey); ok {
				senderAvatarLocal = cached
			}
		}
		var replyID int64
		if r, ok := u.ReplyTo.(*tg.MessageReplyHeader); ok {
			replyID = int64(r.ReplyToMsgID)
		}
		msg := domain.Message{
			ID:                    int64(u.ID),
			Peer:                  peer,
			SenderID:              senderID,
			SenderPeer:            senderPeer,
			SenderName:            senderName,
			SenderAvatarColor:     pickColor(senderPeer.ID),
			SenderAvatarPhotoID:   avatarMeta.PhotoID,
			SenderAvatarDCID:      avatarMeta.DCID,
			SenderAvatarFileKey:   avatarMeta.FileKey,
			SenderAvatarLocalPath: senderAvatarLocal,
			Outgoing:              u.Out,
			Silent:                u.Silent,
			Date:                  time.Unix(int64(u.Date), 0),
			ReplyToID:             replyID,
			Text:                  u.Message,
			Entities:              convertEntities(u.Entities),
			Status:                domain.StatusSent,
		}
		c.emit(domain.Event{Kind: domain.EventNewMessage, Peer: peer, Message: &msg})
		return nil

	case *tg.UpdateShortChatMessage:
		if u == nil || u.ChatID == 0 {
			return nil
		}
		peer := domain.PeerKey{Type: domain.PeerChat, ID: u.ChatID}
		fromKey := domain.PeerKey{Type: domain.PeerUser, ID: u.FromID}
		c.rememberSenderSource(fromKey, peer, int64(u.ID))
		c.mu.RLock()
		senderName := c.peerTitles[fromKey]
		if senderName == "" {
			senderName = c.peerTitles[peer]
		}
		avatarMeta := c.peerAvatars[fromKey]
		c.mu.RUnlock()
		senderAvatarLocal := ""
		if avatarMeta.FileKey != "" && c.cfg.Cache != nil {
			if cached, ok := c.cfg.Cache.LookupMedia(avatarMeta.FileKey); ok {
				senderAvatarLocal = cached
			}
		}
		var replyID int64
		if r, ok := u.ReplyTo.(*tg.MessageReplyHeader); ok {
			replyID = int64(r.ReplyToMsgID)
		}
		msg := domain.Message{
			ID:                    int64(u.ID),
			Peer:                  peer,
			SenderID:              u.FromID,
			SenderPeer:            fromKey,
			SenderName:            senderName,
			SenderAvatarColor:     pickColor(u.FromID),
			SenderAvatarPhotoID:   avatarMeta.PhotoID,
			SenderAvatarDCID:      avatarMeta.DCID,
			SenderAvatarFileKey:   avatarMeta.FileKey,
			SenderAvatarLocalPath: senderAvatarLocal,
			Outgoing:              u.Out,
			Silent:                u.Silent,
			Date:                  time.Unix(int64(u.Date), 0),
			ReplyToID:             replyID,
			Text:                  u.Message,
			Entities:              convertEntities(u.Entities),
			Status:                domain.StatusSent,
		}
		c.emit(domain.Event{Kind: domain.EventNewMessage, Peer: peer, Message: &msg})
		return nil

	case *tg.UpdatesTooLong:
		c.mu.Lock()
		api := c.api
		canSync := c.authorized && api != nil && !c.resyncing
		if canSync {
			c.resyncing = true
		}
		c.mu.Unlock()
		if canSync {
			go func() {
				defer func() {
					c.mu.Lock()
					c.resyncing = false
					c.mu.Unlock()
				}()
				c.syncAuthorizedSnapshot(ctx, api)
			}()
		}
		return nil

	default:
		return c.dispatcher.Handle(ctx, updates)
	}
}

func (c *Client) registerUpdateHandlers() {
	c.dispatcher.OnNewMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		names := c.rememberEntities(e)
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, names)
				c.emit(domain.Event{Kind: domain.EventNewMessage, Peer: peer, Message: &converted})
			}
		}
		return nil
	})
	c.dispatcher.OnNewChannelMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		names := c.rememberEntities(e)
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, names)
				c.emit(domain.Event{Kind: domain.EventNewMessage, Peer: peer, Message: &converted})
			}
		}
		return nil
	})
	c.dispatcher.OnEditMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateEditMessage) error {
		names := c.rememberEntities(e)
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, names)
				c.emit(domain.Event{Kind: domain.EventMessageEdited, Peer: peer, Message: &converted})
			}
		}
		return nil
	})
	c.dispatcher.OnEditChannelMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateEditChannelMessage) error {
		names := c.rememberEntities(e)
		if msg, ok := u.Message.(*tg.Message); ok {
			peer := tgPeerToKey(msg.PeerID)
			if !peer.IsZero() {
				converted := c.convertMessage(peer, msg, names)
				c.emit(domain.Event{Kind: domain.EventMessageEdited, Peer: peer, Message: &converted})
			}
		}
		return nil
	})
	c.dispatcher.OnDeleteMessages(func(_ context.Context, _ tg.Entities, u *tg.UpdateDeleteMessages) error {
		ids := make([]int64, len(u.Messages))
		for i, id := range u.Messages {
			ids[i] = int64(id)
		}
		c.emit(domain.Event{Kind: domain.EventMessagesDeleted, MessageIDs: ids})
		return nil
	})
	c.dispatcher.OnDeleteChannelMessages(func(_ context.Context, _ tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		ids := make([]int64, len(u.Messages))
		for i, id := range u.Messages {
			ids[i] = int64(id)
		}
		c.emit(domain.Event{
			Kind:       domain.EventMessagesDeleted,
			Peer:       domain.PeerKey{Type: domain.PeerChannel, ID: u.ChannelID},
			MessageIDs: ids,
		})
		return nil
	})
	c.dispatcher.OnReadHistoryOutbox(func(_ context.Context, _ tg.Entities, u *tg.UpdateReadHistoryOutbox) error {
		peer := tgPeerToKey(u.Peer)
		if !peer.IsZero() {
			c.emit(domain.Event{Kind: domain.EventOutboxRead, Peer: peer, MaxReadID: int64(u.MaxID)})
		}
		return nil
	})
	c.dispatcher.OnReadChannelOutbox(func(_ context.Context, _ tg.Entities, u *tg.UpdateReadChannelOutbox) error {
		c.emit(domain.Event{
			Kind:      domain.EventOutboxRead,
			Peer:      domain.PeerKey{Type: domain.PeerChannel, ID: u.ChannelID},
			MaxReadID: int64(u.MaxID),
		})
		return nil
	})
}

func (c *Client) convertMessage(peer domain.PeerKey, msg *tg.Message, names map[int64]string) domain.Message {
	senderName := ""
	var (
		senderID   int64
		senderPeer domain.PeerKey
	)
	if msg.FromID != nil {
		senderPeer = tgPeerToKey(msg.FromID)
		senderID = senderPeer.ID
		if senderPeer.Type == domain.PeerUser && names != nil && names[senderID] != "" {
			senderName = names[senderID]
		} else {
			c.mu.RLock()
			senderName = c.peerTitles[senderPeer]
			c.mu.RUnlock()
		}
	} else if peer.Type == domain.PeerUser {
		if msg.Out {
			c.mu.RLock()
			selfID := c.selfID
			c.mu.RUnlock()
			if selfID != 0 {
				senderPeer = domain.PeerKey{Type: domain.PeerUser, ID: selfID}
				senderID = selfID
			}
		} else {
			senderPeer = peer
			senderID = peer.ID
		}
	} else if peer.Type == domain.PeerChannel || peer.Type == domain.PeerChat {
		senderPeer = peer
		senderID = peer.ID
	}
	if !senderPeer.IsZero() && msg.ID > 0 && (peer.Type == domain.PeerChannel || peer.Type == domain.PeerChat) && senderPeer != peer {
		c.rememberSenderSource(senderPeer, peer, int64(msg.ID))
	}
	c.mu.RLock()
	if senderName == "" {
		if !senderPeer.IsZero() {
			senderName = c.peerTitles[senderPeer]
		}
		if senderName == "" {
			senderName = c.peerTitles[peer]
		}
	}
	avatarMeta := c.peerAvatars[senderPeer]
	c.mu.RUnlock()

	senderAvatarLocal := ""
	if avatarMeta.FileKey != "" && c.cfg.Cache != nil {
		if cached, ok := c.cfg.Cache.LookupMedia(avatarMeta.FileKey); ok {
			senderAvatarLocal = cached
		}
	}
	var replyID int64
	if r, ok := msg.ReplyTo.(*tg.MessageReplyHeader); ok {
		replyID = int64(r.ReplyToMsgID)
	}
	var editDate time.Time
	if msg.EditDate > 0 {
		editDate = time.Unix(int64(msg.EditDate), 0)
	}
	media, inlineThumb, thumbStripped := convertMedia(msg.Media, msg.Message)
	if media != nil && c.cfg.Cache != nil {
		if media.FileKey != "" {
			if localPath, ok := c.cfg.Cache.LookupMedia(media.FileKey); ok {
				media.LocalPath = localPath
				media.Progress = 1
			}
		}
		if media.ThumbFileKey != "" {
			if thumbPath, ok := c.cfg.Cache.LookupMedia(media.ThumbFileKey); ok {
				media.ThumbLocalPath = thumbPath
			} else if len(inlineThumb) > 0 {
				ext := mediax.DetectImageExt(inlineThumb)
				thumbMime := mime.TypeByExtension(ext)
				if thumbMime == "" {
					thumbMime = "image/jpeg"
				}
				cacheKey := media.ThumbFileKey
				if thumbStripped && media.IsDocument && media.ThumbSize != "" {
					cacheKey = media.ThumbFileKey + "_stripped"
				}
				thumbDest := filepath.Join(c.cfg.Cache.MediaDir(), cacheKey+ext)
				if err := os.WriteFile(thumbDest, inlineThumb, 0o600); err == nil {
					_ = c.cfg.Cache.PutMedia(cacheKey, thumbDest, thumbMime, int64(len(inlineThumb)))
					media.ThumbLocalPath = thumbDest
					// If a photo only carried an inline PhotoCachedSize (no downloadable ThumbSize),
					// treat the cached inline image as LocalPath directly instead of issuing an empty ThumbSize RPC.
					if media.Kind == domain.MediaPhoto && !media.IsDocument && media.LocalPath == "" && media.ThumbSize == "" && !thumbStripped {
						media.LocalPath = thumbDest
						media.Progress = 1
						if media.FileKey != "" {
							_ = c.cfg.Cache.PutMedia(media.FileKey, thumbDest, thumbMime, int64(len(inlineThumb)))
						}
					}
				}
			}
		}
	}
	text := msg.Message
	if text == "" && media == nil && msg.Media != nil {
		text = "[媒体消息]"
	}
	avatarColor := ""
	if senderID != 0 {
		avatarColor = pickColor(senderID)
	}
	return domain.Message{
		ID:                    int64(msg.ID),
		Peer:                  peer,
		SenderID:              senderID,
		SenderPeer:            senderPeer,
		SenderName:            senderName,
		SenderAvatarColor:     avatarColor,
		SenderAvatarPhotoID:   avatarMeta.PhotoID,
		SenderAvatarDCID:      avatarMeta.DCID,
		SenderAvatarFileKey:   avatarMeta.FileKey,
		SenderAvatarLocalPath: senderAvatarLocal,
		Outgoing:              msg.Out,
		Silent:                msg.Silent,
		Date:                  time.Unix(int64(msg.Date), 0),
		EditDate:              editDate,
		ReplyToID:             replyID,
		Text:                  text,
		Entities:              convertEntities(msg.Entities),
		Media:                 media,
		ReplyMarkup:           convertReplyMarkup(msg.ReplyMarkup),
		Status:                domain.StatusSent,
	}
}

func convertEntities(raw []tg.MessageEntityClass) []domain.TextEntity {
	if len(raw) == 0 {
		return nil
	}
	out := make([]domain.TextEntity, 0, len(raw))
	for _, e := range raw {
		switch v := e.(type) {
		case *tg.MessageEntityBold:
			out = append(out, domain.TextEntity{Type: domain.EntityBold, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityItalic:
			out = append(out, domain.TextEntity{Type: domain.EntityItalic, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityStrike:
			out = append(out, domain.TextEntity{Type: domain.EntityStrike, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityCode:
			out = append(out, domain.TextEntity{Type: domain.EntityCode, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityPre:
			out = append(out, domain.TextEntity{Type: domain.EntityPre, Offset: v.Offset, Length: v.Length, Language: v.Language})
		case *tg.MessageEntityURL:
			out = append(out, domain.TextEntity{Type: domain.EntityURL, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityTextURL:
			out = append(out, domain.TextEntity{Type: domain.EntityURL, Offset: v.Offset, Length: v.Length, URL: v.URL})
		case *tg.MessageEntityMention:
			out = append(out, domain.TextEntity{Type: domain.EntityMention, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityBotCommand:
			out = append(out, domain.TextEntity{Type: domain.EntityBotCommand, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntitySpoiler:
			out = append(out, domain.TextEntity{Type: domain.EntitySpoiler, Offset: v.Offset, Length: v.Length})
		case *tg.MessageEntityBlockquote:
			out = append(out, domain.TextEntity{Type: domain.EntityQuote, Offset: v.Offset, Length: v.Length})
		}
	}
	return out
}

func pickBestAltDocument(docs []tg.DocumentClass) *tg.Document {
	var best *tg.Document
	for _, raw := range docs {
		d, ok := raw.(*tg.Document)
		if !ok || d == nil || d.ID == 0 {
			continue
		}
		if best == nil {
			best = d
			continue
		}
		bestHasRef := len(best.FileReference) > 0
		candHasRef := len(d.FileReference) > 0
		if candHasRef && !bestHasRef {
			best = d
			continue
		}
		if candHasRef == bestHasRef && d.Size > best.Size {
			best = d
		}
	}
	return best
}

func extractInlinePhotoThumb(sizes []tg.PhotoSizeClass) (inline []byte, stripped bool) {
	var strippedBytes []byte
	for _, sz := range sizes {
		switch s := sz.(type) {
		case *tg.PhotoCachedSize:
			if len(s.Bytes) > len(inline) {
				inline = append([]byte(nil), s.Bytes...)
			}
		case *tg.PhotoStrippedSize:
			if len(s.Bytes) > 0 && len(strippedBytes) == 0 {
				if expanded, err := thumbnail.Expand(s.Bytes); err == nil && len(expanded) > 0 {
					strippedBytes = expanded
				}
			}
		}
	}
	if len(inline) == 0 && len(strippedBytes) > 0 {
		return strippedBytes, true
	}
	return inline, false
}

func convertMedia(m tg.MessageMediaClass, caption string) (*domain.MediaAttachment, []byte, bool) {
	if m == nil {
		return nil, nil, false
	}
	switch v := m.(type) {
	case *tg.MessageMediaPhoto:
		photo, ok := v.Photo.(*tg.Photo)
		if !ok {
			return nil, nil, false
		}
		var (
			bestType      string
			bestW         int
			bestH         int
			bestSize      int64
			cachedW       int
			cachedH       int
			inlineThumb   []byte
			strippedThumb []byte
		)
		for _, sz := range photo.Sizes {
			switch s := sz.(type) {
			case *tg.PhotoSize:
				if s.W*s.H >= bestW*bestH {
					bestType, bestW, bestH, bestSize = s.Type, s.W, s.H, int64(s.Size)
				}
			case *tg.PhotoSizeProgressive:
				if s.W*s.H >= bestW*bestH {
					bestType, bestW, bestH = s.Type, s.W, s.H
					if len(s.Sizes) > 0 {
						bestSize = int64(s.Sizes[len(s.Sizes)-1])
					}
				}
			case *tg.PhotoCachedSize:
				if len(s.Bytes) > len(inlineThumb) {
					inlineThumb = append([]byte(nil), s.Bytes...)
					cachedW, cachedH = s.W, s.H
				}
			case *tg.PhotoStrippedSize:
				if len(s.Bytes) > 0 && len(strippedThumb) == 0 {
					if expanded, err := thumbnail.Expand(s.Bytes); err == nil && len(expanded) > 0 {
						strippedThumb = expanded
					}
				}
			}
		}
		isStripped := false
		if len(inlineThumb) == 0 && len(strippedThumb) > 0 {
			inlineThumb = strippedThumb
			isStripped = true
		}
		if bestW == 0 && cachedW > 0 {
			bestW, bestH = cachedW, cachedH
		}
		if bestSize == 0 && len(inlineThumb) > 0 {
			bestSize = int64(len(inlineThumb))
		}
		return &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileKey:       fmt.Sprintf("photo_%d_%s", photo.ID, bestType),
			FileID:        photo.ID,
			AccessHash:    photo.AccessHash,
			FileReference: append([]byte(nil), photo.FileReference...),
			ThumbSize:     bestType,
			ThumbFileKey:  fmt.Sprintf("photo_thumb_%d", photo.ID),
			DCID:          photo.DCID,
			FileName:      fmt.Sprintf("photo_%d.jpg", photo.ID),
			MimeType:      "image/jpeg",
			SizeBytes:     bestSize,
			Width:         bestW,
			Height:        bestH,
			Caption:       caption,
		}, inlineThumb, isStripped

	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok || doc == nil || doc.ID == 0 {
			doc = pickBestAltDocument(v.AltDocuments)
		}
		if doc == nil {
			return nil, nil, false
		}
		kind := domain.MediaDocument
		fileName := fmt.Sprintf("file_%d", doc.ID)
		var (
			width, height int
			duration      float64
			animated      bool
			waveform      []byte
		)
		for _, attr := range doc.Attributes {
			switch a := attr.(type) {
			case *tg.DocumentAttributeFilename:
				if a.FileName != "" {
					fileName = a.FileName
				}
			case *tg.DocumentAttributeImageSize:
				width, height = a.W, a.H
			case *tg.DocumentAttributeVideo:
				if kind != domain.MediaSticker {
					kind = domain.MediaVideo
				}
				width, height = a.W, a.H
				duration = a.Duration
			case *tg.DocumentAttributeAnimated:
				animated = true
			case *tg.DocumentAttributeAudio:
				if a.Voice {
					kind = domain.MediaVoice
				}
				duration = float64(a.Duration)
				if wf, ok := a.GetWaveform(); ok && len(wf) > 0 {
					waveform = append([]byte(nil), wf...)
				}
			case *tg.DocumentAttributeSticker:
				kind = domain.MediaSticker
			}
		}
		mimeLower := strings.ToLower(strings.TrimSpace(doc.MimeType))
		extLower := strings.ToLower(filepath.Ext(fileName))
		if kind == domain.MediaDocument {
			switch {
			case mimeLower == "image/gif" || extLower == ".gif":
				kind = domain.MediaVideo
				animated = true
			case strings.HasPrefix(mimeLower, "video/") || animated ||
				extLower == ".webm" || extLower == ".mp4" || extLower == ".mov" ||
				extLower == ".m4v" || extLower == ".mkv" || extLower == ".avi":
				kind = domain.MediaVideo
			case (strings.HasPrefix(mimeLower, "image/") && mimeLower != "image/svg+xml") ||
				extLower == ".webp" || extLower == ".png" || extLower == ".jpg" ||
				extLower == ".jpeg" || extLower == ".bmp":
				kind = domain.MediaPhoto
			}
		}
		if kind == domain.MediaSticker && (mimeLower == "video/webm" || extLower == ".webm") {
			animated = true
		}
		if fileName == fmt.Sprintf("file_%d", doc.ID) {
			switch {
			case kind == domain.MediaVoice:
				fileName += ".ogg"
			case mimeLower == "image/webp":
				fileName += ".webp"
			case mimeLower == "video/webm":
				fileName += ".webm"
			case mimeLower == "application/x-tgsticker":
				fileName += ".tgs"
			case mimeLower == "image/gif":
				fileName += ".gif"
			default:
				if exts, err := mime.ExtensionsByType(doc.MimeType); err == nil && len(exts) > 0 {
					fileName += exts[0]
				} else if kind == domain.MediaVideo {
					fileName += ".mp4"
				} else if kind == domain.MediaSticker {
					fileName += ".webp"
				}
			}
		}

		// Pick best downloadable poster thumbnail (or inline PhotoCachedSize / PhotoStrippedSize)
		// for video, sticker, and document previews.
		var (
			thumbType     string
			thumbArea     int
			inlineThumb   []byte
			strippedThumb []byte
		)
		for _, sz := range doc.Thumbs {
			switch s := sz.(type) {
			case *tg.PhotoSize:
				if s.W*s.H >= thumbArea {
					thumbType, thumbArea = s.Type, s.W*s.H
				}
			case *tg.PhotoSizeProgressive:
				if s.W*s.H >= thumbArea {
					thumbType, thumbArea = s.Type, s.W*s.H
				}
			case *tg.PhotoCachedSize:
				if len(s.Bytes) > len(inlineThumb) {
					inlineThumb = append([]byte(nil), s.Bytes...)
				}
			case *tg.PhotoStrippedSize:
				if len(s.Bytes) > 0 && len(strippedThumb) == 0 {
					if expanded, err := thumbnail.Expand(s.Bytes); err == nil && len(expanded) > 0 {
						strippedThumb = expanded
					}
				}
			}
		}
		isStripped := false
		if len(inlineThumb) == 0 && len(strippedThumb) > 0 {
			inlineThumb = strippedThumb
			isStripped = true
		}
		if len(inlineThumb) == 0 {
			if cover, ok := v.VideoCover.(*tg.Photo); ok && cover != nil {
				inlineThumb, isStripped = extractInlinePhotoThumb(cover.Sizes)
			}
		}
		thumbFileKey := ""
		if thumbType != "" {
			thumbFileKey = fmt.Sprintf("doc_thumb_%d_%s", doc.ID, thumbType)
		} else if len(inlineThumb) > 0 {
			thumbFileKey = fmt.Sprintf("doc_thumb_%d_cached", doc.ID)
		}

		return &domain.MediaAttachment{
			Kind:          kind,
			IsDocument:    true,
			Animated:      animated,
			FileKey:       fmt.Sprintf("doc_%d", doc.ID),
			FileID:        doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: append([]byte(nil), doc.FileReference...),
			ThumbSize:     thumbType,
			ThumbFileKey:  thumbFileKey,
			DCID:          doc.DCID,
			FileName:      fileName,
			MimeType:      doc.MimeType,
			SizeBytes:     doc.Size,
			Width:         width,
			Height:        height,
			Duration:      duration,
			Waveform:      waveform,
			Caption:       caption,
		}, inlineThumb, isStripped
	}
	return nil, nil, false
}

func summarizeMessage(msg *tg.Message) string {
	if msg.Message != "" {
		return msg.Message
	}
	if media, _, _ := convertMedia(msg.Media, ""); media != nil {
		switch {
		case media.Kind == domain.MediaPhoto:
			return "[图片]"
		case media.Kind == domain.MediaVideo && media.Animated:
			return "[GIF]"
		case media.Kind == domain.MediaVideo:
			return "[视频]"
		case media.Kind == domain.MediaVoice:
			return "[语音]"
		case media.Kind == domain.MediaSticker:
			return "[贴纸]"
		default:
			return "[文件] " + media.FileName
		}
	}
	if msg.Media != nil {
		return "[媒体消息]"
	}
	return ""
}

func isStaticImageExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func isVideoExt(ext string) bool {
	switch ext {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi":
		return true
	default:
		return false
	}
}

func (c *Client) rememberPeer(key domain.PeerKey, accessHash int64, title string) {
	c.rememberPeerFull(key, accessHash, title, "")
}

func (c *Client) rememberPeerFull(key domain.PeerKey, accessHash int64, title string, username string) {
	if key.IsZero() {
		return
	}
	c.mu.Lock()
	prevHash := c.accessHashes[key]
	if accessHash != 0 {
		c.accessHashes[key] = accessHash
	}
	if title != "" {
		c.peerTitles[key] = title
	}
	cache := c.cfg.Cache
	c.mu.Unlock()

	if cache != nil && ((accessHash != 0 && accessHash != prevHash) || username != "") {
		_ = cache.SavePeerAccessHash(key, accessHash, title, username)
	}
}

func (c *Client) rememberPeerAvatar(key domain.PeerKey, photoID int64, dcID int, fileKey string, clearPhoto bool, minHash int64) {
	if key.IsZero() {
		return
	}
	c.mu.Lock()
	meta := c.peerAvatars[key]
	if photoID != 0 {
		meta.PhotoID = photoID
		meta.DCID = dcID
		meta.FileKey = fileKey
	} else if clearPhoto {
		meta.PhotoID = 0
		meta.DCID = 0
		meta.FileKey = ""
	}
	if minHash != 0 {
		meta.MinHash = minHash
	}
	c.peerAvatars[key] = meta
	c.mu.Unlock()
}

func (c *Client) rememberSenderSource(senderPeer, chatPeer domain.PeerKey, msgID int64) {
	if senderPeer.IsZero() || chatPeer.IsZero() || msgID <= 0 {
		return
	}
	c.mu.Lock()
	prev := c.peerMsgSource[senderPeer]
	if prev.MsgID == 0 || prev.ChatPeer != chatPeer || msgID > prev.MsgID {
		c.peerMsgSource[senderPeer] = peerMsgRef{ChatPeer: chatPeer, MsgID: msgID}
	}
	c.mu.Unlock()
}

func (c *Client) rememberUser(u *tg.User) string {
	if u == nil {
		return ""
	}
	name := formatUserName(u)
	key := domain.PeerKey{Type: domain.PeerUser, ID: u.ID}
	hash := u.AccessHash
	var minHash int64
	if u.Min {
		// Telegram Min entities carry a restricted access_hash that is invalid for getMessages/getHistory
		// but can still help download avatars alongside InputPeerUserFromMessage.
		minHash = u.AccessHash
		hash = 0
	}
	c.rememberPeerFull(key, hash, name, u.Username)
	switch p := u.Photo.(type) {
	case *tg.UserProfilePhoto:
		if p.PhotoID != 0 {
			c.rememberPeerAvatar(key, p.PhotoID, p.DCID, fmt.Sprintf("avatar_user_%d_%d", u.ID, p.PhotoID), false, minHash)
		} else if minHash != 0 {
			c.rememberPeerAvatar(key, 0, 0, "", false, minHash)
		}
	case *tg.UserProfilePhotoEmpty:
		c.rememberPeerAvatar(key, 0, 0, "", true, minHash)
	default:
		if minHash != 0 {
			c.rememberPeerAvatar(key, 0, 0, "", false, minHash)
		}
	}
	return name
}

func (c *Client) rememberChat(ch *tg.Chat) {
	if ch == nil {
		return
	}
	key := domain.PeerKey{Type: domain.PeerChat, ID: ch.ID}
	c.rememberPeerFull(key, 0, ch.Title, "")
	switch p := ch.Photo.(type) {
	case *tg.ChatPhoto:
		if p.PhotoID != 0 {
			c.rememberPeerAvatar(key, p.PhotoID, p.DCID, fmt.Sprintf("avatar_chat_%d_%d", ch.ID, p.PhotoID), false, 0)
		}
	case *tg.ChatPhotoEmpty:
		c.rememberPeerAvatar(key, 0, 0, "", true, 0)
	}
}

func (c *Client) rememberChannel(ch *tg.Channel) {
	if ch == nil {
		return
	}
	key := domain.PeerKey{Type: domain.PeerChannel, ID: ch.ID}
	hash := ch.AccessHash
	var minHash int64
	if ch.Min {
		// Never overwrite a real channel access_hash with a Min hash (which causes 400 CHANNEL_INVALID).
		minHash = ch.AccessHash
		hash = 0
	}
	c.rememberPeerFull(key, hash, ch.Title, ch.Username)
	switch p := ch.Photo.(type) {
	case *tg.ChatPhoto:
		if p.PhotoID != 0 {
			c.rememberPeerAvatar(key, p.PhotoID, p.DCID, fmt.Sprintf("avatar_channel_%d_%d", ch.ID, p.PhotoID), false, minHash)
		} else if minHash != 0 {
			c.rememberPeerAvatar(key, 0, 0, "", false, minHash)
		}
	case *tg.ChatPhotoEmpty:
		c.rememberPeerAvatar(key, 0, 0, "", true, minHash)
	default:
		if minHash != 0 {
			c.rememberPeerAvatar(key, 0, 0, "", false, minHash)
		}
	}
}

func (c *Client) rememberChats(rawChats []tg.ChatClass) {
	for _, ch := range rawChats {
		switch v := ch.(type) {
		case *tg.Chat:
			c.rememberChat(v)
		case *tg.Channel:
			c.rememberChannel(v)
		}
	}
}

func isPeerAccessHashError(err error) bool {
	return tgerr.Is(err, "CHANNEL_INVALID", "CHANNEL_PRIVATE", "PEER_ID_INVALID", "USER_ID_INVALID")
}

// recoverPeerAccessHash attempts to refresh a missing or rejected AccessHash for a channel/user
// via cached public @username resolution or fresh main/archive dialog snapshots.
func (c *Client) recoverPeerAccessHash(ctx context.Context, api *tg.Client, peer domain.PeerKey, failedHash int64) (int64, bool) {
	if api == nil || (peer.Type != domain.PeerChannel && peer.Type != domain.PeerUser) {
		return 0, false
	}
	recCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// 0. Check SQLite peers cache in case memory held a stale/empty hash.
	if c.cfg.Cache != nil {
		if h := c.cfg.Cache.PeerAccessHash(peer); h != 0 && h != failedHash {
			c.rememberPeerFull(peer, h, "", "")
			return h, true
		}
	}

	// 1. Try resolving cached @username (fast single RPC for public channels/users).
	if c.cfg.Cache != nil {
		if username := c.cfg.Cache.PeerUsername(peer); username != "" {
			if res, err := api.ContactsResolveUsername(recCtx, &tg.ContactsResolveUsernameRequest{Username: username}); err == nil && res != nil {
				for _, u := range res.Users {
					if user, ok := u.(*tg.User); ok {
						c.rememberUser(user)
					}
				}
				c.rememberChats(res.Chats)
				if h := c.resolveAccessHash(peer); h != 0 && h != failedHash {
					return h, true
				}
			}
		}
	}

	// 2. Refresh main & archived dialogs plus custom chat folders so channels outside startup cache recover their full AccessHash.
	_, _ = c.loadDialogsByFolder(recCtx, api, domain.PeerFolderMain, 100)
	if h := c.resolveAccessHash(peer); h != 0 && h != failedHash {
		return h, true
	}
	_, _ = c.loadDialogsByFolder(recCtx, api, domain.PeerFolderArchive, 50)
	if h := c.resolveAccessHash(peer); h != 0 && h != failedHash {
		return h, true
	}
	_, _ = c.LoadDialogFilters(recCtx)
	if h := c.resolveAccessHash(peer); h != 0 && h != failedHash {
		return h, true
	}
	return 0, false
}

func (c *Client) resolveAccessHash(peer domain.PeerKey) int64 {
	c.mu.RLock()
	hash := c.accessHashes[peer]
	c.mu.RUnlock()
	if hash == 0 && c.cfg.Cache != nil {
		hash = c.cfg.Cache.PeerAccessHash(peer)
	}
	return hash
}

func (c *Client) toInputPeer(peer domain.PeerKey) (tg.InputPeerClass, error) {
	hash := c.resolveAccessHash(peer)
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

func newBaseDialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   mtprotoDialTimeout,
		KeepAlive: mtprotoKeepAlive,
	}
}

func configureTCPKeepAlive(conn net.Conn) {
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(mtprotoKeepAlive)
	}
}

func buildResolver(cfg domain.ProxyConfig) (dcs.Resolver, error) {
	baseDialer := newBaseDialer()
	switch cfg.Type {
	case "", domain.ProxyNone:
		return dcs.Plain(dcs.PlainOptions{
			Rand: rand.Reader,
			Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
				dctx, cancel := context.WithTimeout(ctx, mtprotoDialTimeout)
				defer cancel()
				conn, err := baseDialer.DialContext(dctx, network, target)
				if err == nil {
					configureTCPKeepAlive(conn)
				}
				return conn, err
			},
		}), nil
	case domain.ProxySOCKS5:
		addr := cfg.Address()
		if addr == "" {
			return nil, errors.New("SOCKS5 代理地址或端口为空")
		}
		var proxyAuth *xproxy.Auth
		if cfg.Username != "" || cfg.Password != "" {
			proxyAuth = &xproxy.Auth{User: cfg.Username, Password: cfg.Password}
		}
		dialer, err := xproxy.SOCKS5("tcp", addr, proxyAuth, baseDialer)
		if err != nil {
			return nil, err
		}
		return dcs.Plain(dcs.PlainOptions{
			Rand: rand.Reader,
			Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
				dctx, cancel := context.WithTimeout(ctx, mtprotoDialTimeout)
				defer cancel()
				var (
					conn net.Conn
					derr error
				)
				if cd, ok := dialer.(xproxy.ContextDialer); ok {
					conn, derr = cd.DialContext(dctx, network, target)
				} else {
					conn, derr = dialer.Dial(network, target)
				}
				if derr == nil {
					configureTCPKeepAlive(conn)
				}
				return conn, derr
			},
		}), nil
	case domain.ProxyHTTP:
		addr := cfg.Address()
		if addr == "" {
			return nil, errors.New("HTTP 代理地址或端口为空")
		}
		return dcs.Plain(dcs.PlainOptions{
			Rand: rand.Reader,
			Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
				return dialHTTPConnect(ctx, addr, target, cfg.Username, cfg.Password)
			},
		}), nil
	default:
		return dcs.Plain(dcs.PlainOptions{
			Rand: rand.Reader,
			Dial: baseDialer.DialContext,
		}), nil
	}
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func dialHTTPConnect(ctx context.Context, proxyAddr, target, user, pass string) (net.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, mtprotoDialTimeout)
	defer cancel()

	d := newBaseDialer()
	conn, err := d.DialContext(dctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	configureTCPKeepAlive(conn)

	// Bound the HTTP CONNECT write/response handshake so a hung proxy can never wedge reconnect forever.
	deadline := time.Now().Add(mtprotoDialTimeout)
	if ctxDeadline, ok := dctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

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
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("HTTP 代理 CONNECT 失败: %s", resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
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

func (c *Client) authToProfile(res *tg.AuthAuthorization) domain.AccountProfile {
	if res != nil {
		if u, ok := res.User.(*tg.User); ok {
			c.rememberUser(u)
			return c.userToProfile(u)
		}
	}
	return domain.AccountProfile{
		ID:           c.cfg.Account.ID,
		FirstName:    "Telegram",
		AvatarColor:  "#2AABEE",
		LastActiveAt: time.Now(),
		Proxy:        c.cfg.Account.Proxy,
		Connection:   domain.ConnConnected,
	}
}

func (c *Client) userToProfile(u *tg.User) domain.AccountProfile {
	prof := domain.AccountProfile{
		ID:           c.cfg.Account.ID,
		UserID:       u.ID,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Username:     u.Username,
		Phone:        u.Phone,
		AvatarColor:  pickColor(u.ID),
		LastActiveAt: time.Now(),
		Proxy:        c.cfg.Account.Proxy,
		Connection:   domain.ConnConnected,
	}
	if p, ok := u.Photo.(*tg.UserProfilePhoto); ok && p.PhotoID != 0 {
		prof.AvatarPhotoID = p.PhotoID
		prof.AvatarDCID = p.DCID
		prof.AvatarFileKey = fmt.Sprintf("avatar_self_%d_%d", u.ID, p.PhotoID)
		if c.cfg.Cache != nil {
			if cached, found := c.cfg.Cache.LookupMedia(prof.AvatarFileKey); found {
				prof.AvatarLocalPath = cached
			}
		}
	}
	return prof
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
