package mock

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
)

// SeedAccounts returns initial multi-account demo profiles for offline UI preview and tests.
func SeedAccounts() []domain.AccountProfile {
	now := time.Now()
	return []domain.AccountProfile{
		{
			ID:           "acc_work",
			UserID:       10001,
			FirstName:    "Alex",
			LastName:     "Chen",
			Username:     "alex_dev",
			Phone:        "+86 138 0013 8000",
			Bio:          "Go & Systems Engineer · Building TelegramGO",
			AvatarColor:  "#2AABEE",
			LastUnread:   5,
			LastActiveAt: now,
			Connection:   domain.ConnSleeping,
		},
		{
			ID:           "acc_personal",
			UserID:       10002,
			FirstName:    "Lin",
			LastName:     "Personal",
			Username:     "lin_life",
			Phone:        "+1 415 555 0199",
			Bio:          "Photography, coffee & open source",
			AvatarColor:  "#8B5CF6",
			LastUnread:   2,
			LastActiveAt: now.Add(-15 * time.Minute),
			Connection:   domain.ConnSleeping,
		},
	}
}

// Client is an in-memory multi-account mock implementation of backend.Backend.
type Client struct {
	mu        sync.Mutex
	account   domain.AccountProfile
	dialogs   []domain.Dialog
	messages  map[string][]domain.Message
	nextMsgID int64
	onEvent   func(domain.Event)
	cancel    context.CancelFunc
	connected bool
	syncDelay time.Duration
	autoReply bool
}

// Option customizes Mock behavior (for deterministic unit tests vs interactive demo).
type Option func(*Client)

// WithSyncDelay sets the simulated connection/sync delay.
func WithSyncDelay(d time.Duration) Option {
	return func(c *Client) { c.syncDelay = d }
}

// WithAutoReply enables or disables simulated peer replies when sending messages.
func WithAutoReply(enabled bool) Option {
	return func(c *Client) { c.autoReply = enabled }
}

// NewFactory creates a backend.Factory backed by deterministic in-memory mock data per account.
func NewFactory(opts ...Option) backend.Factory {
	var mu sync.Mutex
	instances := make(map[domain.AccountID]*Client)

	return func(cfg backend.Config) (backend.Backend, error) {
		mu.Lock()
		defer mu.Unlock()
		if existing, ok := instances[cfg.Account.ID]; ok {
			existing.mu.Lock()
			existing.account = cfg.Account
			existing.mu.Unlock()
			return existing, nil
		}
		c := newMockClient(cfg.Account, opts...)
		instances[cfg.Account.ID] = c
		return c, nil
	}
}

func newMockClient(acc domain.AccountProfile, opts ...Option) *Client {
	c := &Client{
		account:   acc,
		messages:  make(map[string][]domain.Message),
		nextMsgID: 1000,
		syncDelay: 120 * time.Millisecond,
		autoReply: true,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.seedData()
	return c
}

func (c *Client) seedData() {
	now := time.Now()
	switch c.account.ID {
	case "acc_work":
		p1 := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
		p2 := domain.PeerKey{Type: domain.PeerUser, ID: 2002}
		p3 := domain.PeerKey{Type: domain.PeerChannel, ID: 2003}
		p4 := domain.PeerKey{Type: domain.PeerUser, ID: 2004}

		c.dialogs = []domain.Dialog{
			{
				Peer:              p1,
				Title:             "TelegramGO 核心开发组",
				Username:          "telegramgo_dev",
				AvatarColor:       "#0EA5E9",
				IsPinned:          true,
				PinnedOrder:       1,
				MemberCount:       12,
				LastMessageID:     104,
				LastMessageSender: "Maya",
				LastMessageText:   "MyGo Native UI 虚拟列表滚动非常顺滑，内存不到 35MB！",
				LastMessageAt:     now.Add(-2 * time.Minute),
				UnreadCount:       3,
			},
			{
				Peer:            p2,
				Title:           "Egoist",
				Username:        "egoist",
				AvatarColor:     "#10B981",
				IsOnline:        true,
				LastMessageID:   203,
				LastMessageText: "试试 ui.NewSelector 来高亮 Rail 栏当前账号，切换只会重绘两行。",
				LastMessageAt:   now.Add(-18 * time.Minute),
				UnreadCount:     2,
			},
			{
				Peer:            p3,
				Title:           "Go & MTProto 技术周刊",
				Username:        "go_mtproto_news",
				AvatarColor:     "#F59E0B",
				IsVerified:      true,
				MemberCount:     18420,
				LastMessageID:   302,
				LastMessageText: "gotd/td updates.Manager 断线差量同步最佳实践发布",
				LastMessageAt:   now.Add(-2 * time.Hour),
				UnreadCount:     0,
			},
			{
				Peer:            p4,
				Title:           "Saved Messages",
				AvatarColor:     "#3B82F6",
				LastMessageID:   401,
				LastMessageText: "TODO: 测试 Cmd+1/2 快速切号与 3 秒断连防抖",
				LastMessageAt:   now.Add(-6 * time.Hour),
				UnreadCount:     0,
			},
		}

		c.messages[p1.String()] = []domain.Message{
			{ID: 101, Peer: p1, SenderName: "Kenji", Outgoing: false, Date: now.Add(-45 * time.Minute), Text: "我们这次决定直接用纯 Go + MyGo Native UI + gotd/td，零 CGO 交叉编译太香了。", Status: domain.StatusRead},
			{ID: 102, Peer: p1, SenderName: "Alex Chen", Outgoing: true, Date: now.Add(-30 * time.Minute), Text: "是的！多账号采用最左侧窄 Rail 栏，且只保持当前活跃账号长连接，切号瞬间读本地缓存再补齐差量。", Status: domain.StatusRead},
			{ID: 103, Peer: p1, SenderName: "Maya", Outgoing: false, Date: now.Add(-10 * time.Minute), Text: "刚刚在 macOS 和 Linux 上跑完 ui.NewTester 无窗口单测，全部零泄漏通过。", Status: domain.StatusRead},
			{ID: 104, Peer: p1, SenderName: "Maya", Outgoing: false, Date: now.Add(-2 * time.Minute), Text: "MyGo Native UI 虚拟列表滚动非常顺滑，内存不到 35MB！", Status: domain.StatusSent},
		}
		c.messages[p2.String()] = []domain.Message{
			{ID: 201, Peer: p2, SenderName: "Alex Chen", Outgoing: true, Date: now.Add(-40 * time.Minute), Text: "MyGo 1.0 的 Signal + Post 模型写 IM 客户端体验特别好。", Status: domain.StatusRead},
			{ID: 202, Peer: p2, SenderName: "Egoist", Outgoing: false, Date: now.Add(-25 * time.Minute), Text: "记得把后台 goroutine 的事件通过 ctx.Post 派发回主线程，MyGo 会自动合并同一帧的变更。", Status: domain.StatusRead},
			{ID: 203, Peer: p2, SenderName: "Egoist", Outgoing: false, Date: now.Add(-18 * time.Minute), Text: "试试 ui.NewSelector 来高亮 Rail 栏当前账号，切换只会重绘两行。", Status: domain.StatusSent},
		}
		c.messages[p3.String()] = []domain.Message{
			{ID: 301, Peer: p3, SenderName: "Go & MTProto 技术周刊", Outgoing: false, Date: now.Add(-5 * time.Hour), Text: "本期聚焦：如何使用纯 Go 实现支持多账号隔离与 SOCKS5 代理的 Telegram 桌面端。", Status: domain.StatusRead},
			{ID: 302, Peer: p3, SenderName: "Go & MTProto 技术周刊", Outgoing: false, Date: now.Add(-2 * time.Hour), Text: "gotd/td updates.Manager 断线差量同步最佳实践发布", Status: domain.StatusRead},
		}
		c.messages[p4.String()] = []domain.Message{
			{ID: 401, Peer: p4, SenderName: "Alex Chen", Outgoing: true, Date: now.Add(-6 * time.Hour), Text: "TODO: 测试 Cmd+1/2 快速切号与 3 秒断连防抖", Status: domain.StatusRead},
		}

	case "acc_personal":
		p1 := domain.PeerKey{Type: domain.PeerUser, ID: 3001}
		p2 := domain.PeerKey{Type: domain.PeerChat, ID: 3002}
		p3 := domain.PeerKey{Type: domain.PeerChannel, ID: 3003}

		c.dialogs = []domain.Dialog{
			{
				Peer:            p1,
				Title:           "Sora",
				Username:        "sora_photo",
				AvatarColor:     "#EC4899",
				IsOnline:        true,
				IsPinned:        true,
				PinnedOrder:     1,
				LastMessageID:   502,
				LastMessageText: "周末去拍银杏吗？天气预报说是大晴天 ☀️",
				LastMessageAt:   now.Add(-5 * time.Minute),
				UnreadCount:     2,
			},
			{
				Peer:              p2,
				Title:             "周末咖啡探店小队",
				AvatarColor:       "#A855F7",
				MemberCount:       8,
				LastMessageID:     602,
				LastMessageSender: "Taro",
				LastMessageText:   "新开的手冲店在静安寺附近，周六下午两点集合！",
				LastMessageAt:     now.Add(-1 * time.Hour),
				UnreadCount:       0,
			},
			{
				Peer:            p3,
				Title:           "独立设计灵感站",
				Username:        "indie_ui_daily",
				AvatarColor:     "#14B8A6",
				MemberCount:     42900,
				LastMessageID:   701,
				LastMessageText: "极简原生桌面应用的视觉层次与留白技巧",
				LastMessageAt:   now.Add(-3 * time.Hour),
				UnreadCount:     0,
			},
		}

		c.messages[p1.String()] = []domain.Message{
			{ID: 501, Peer: p1, SenderName: "Lin Personal", Outgoing: true, Date: now.Add(-20 * time.Minute), Text: "刚换了 35mm 定焦镜头，准备周末试拍！", Status: domain.StatusRead},
			{ID: 502, Peer: p1, SenderName: "Sora", Outgoing: false, Date: now.Add(-5 * time.Minute), Text: "周末去拍银杏吗？天气预报说是大晴天 ☀️", Status: domain.StatusSent},
		}
		c.messages[p2.String()] = []domain.Message{
			{ID: 601, Peer: p2, SenderName: "Lin Personal", Outgoing: true, Date: now.Add(-90 * time.Minute), Text: "这周打算去哪家店？", Status: domain.StatusRead},
			{ID: 602, Peer: p2, SenderName: "Taro", Outgoing: false, Date: now.Add(-1 * time.Hour), Text: "新开的手冲店在静安寺附近，周六下午两点集合！", Status: domain.StatusRead},
		}
		c.messages[p3.String()] = []domain.Message{
			{ID: 701, Peer: p3, SenderName: "独立设计灵感站", Outgoing: false, Date: now.Add(-3 * time.Hour), Text: "极简原生桌面应用的视觉层次与留白技巧", Status: domain.StatusRead},
		}

	default:
		p1 := domain.PeerKey{Type: domain.PeerUser, ID: 9001}
		c.dialogs = []domain.Dialog{
			{
				Peer:            p1,
				Title:           "Telegram",
				Username:        "telegram",
				AvatarColor:     "#2AABEE",
				IsVerified:      true,
				LastMessageID:   901,
				LastMessageText: "欢迎使用 TelegramGO！你已成功添加新账号。",
				LastMessageAt:   now,
				UnreadCount:     1,
			},
		}
		c.messages[p1.String()] = []domain.Message{
			{ID: 901, Peer: p1, SenderName: "Telegram", Outgoing: false, Date: now, Text: "欢迎使用 TelegramGO！你已成功添加新账号。", Status: domain.StatusSent},
		}
	}
}

func (c *Client) emit(ev domain.Event) {
	c.mu.Lock()
	fn := c.onEvent
	ev.AccountID = c.account.ID
	c.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

// Connect simulates connecting and performing an incremental sync for the active account.
func (c *Client) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.onEvent = onEvent
	c.cancel = cancel
	delay := c.syncDelay
	c.mu.Unlock()

	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnecting})
	if delay > 0 {
		select {
		case <-runCtx.Done():
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSleeping})
			return runCtx.Err()
		case <-time.After(delay / 2):
		}
	}

	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSyncing})
	if delay > 0 {
		select {
		case <-runCtx.Done():
			c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSleeping})
			return runCtx.Err()
		case <-time.After(delay / 2):
		}
	}

	c.mu.Lock()
	c.connected = true
	dialogs := append([]domain.Dialog(nil), c.dialogs...)
	c.mu.Unlock()

	c.emit(domain.Event{Kind: domain.EventDialogsSynced, Dialogs: dialogs})
	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnConnected})

	<-runCtx.Done()

	c.mu.Lock()
	c.connected = false
	c.mu.Unlock()
	c.emit(domain.Event{Kind: domain.EventConnectionChanged, Connection: domain.ConnSleeping})
	return nil
}

// Disconnect puts the mock account back into sleeping state.
func (c *Client) Disconnect() error {
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.connected = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// SendCode simulates sending a 6-digit Telegram verification code.
func (c *Client) SendCode(_ context.Context, phone string) (domain.SentCodeInfo, error) {
	phone = strings.TrimSpace(phone)
	if len(phone) < 5 {
		return domain.SentCodeInfo{}, errors.New("请输入有效的国际手机号（例如 +86 13800138000）")
	}
	return domain.SentCodeInfo{
		PhoneCodeHash: "mock_hash_" + phone,
		CodeLength:    6,
		DeliveryHint:  "演示模式：任意 6 位数字即可登录（输入 222222 体验两步验证）",
	}, nil
}

// SignInCode accepts 5- or 6-digit codes in mock mode; "222222" or "22222" triggers 2FA.
func (c *Client) SignInCode(_ context.Context, phone, _, code string) (bool, string, *domain.AccountProfile, error) {
	code = strings.TrimSpace(code)
	if len(code) < 5 {
		return false, "", nil, errors.New("请输入完整验证码（演示模式任意 6 位数字即可，输入 222222 可体验两步验证）")
	}
	if code == "222222" || code == "22222" {
		return true, "演示密码提示：输入任意非空密码", nil, nil
	}
	profile := c.buildSignedInProfile(phone)
	return false, "", &profile, nil
}

// SignInPassword completes mock 2FA login.
func (c *Client) SignInPassword(_ context.Context, password string) (*domain.AccountProfile, error) {
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("请输入两步验证密码")
	}
	profile := c.buildSignedInProfile(c.account.Phone)
	return &profile, nil
}

// StartQRLogin emits a simulated tg://login token and authorizes after a short demo delay.
func (c *Client) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (*domain.AccountProfile, error) {
	tokenURL := fmt.Sprintf("tg://login?token=demo_%d", time.Now().Unix())
	if onToken != nil {
		onToken(tokenURL, time.Now().Add(30*time.Second))
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(2 * time.Second):
	}
	profile := c.buildSignedInProfile("+86 186 0000 2026")
	return &profile, nil
}

func (c *Client) buildSignedInProfile(phone string) domain.AccountProfile {
	if phone == "" {
		phone = "+86 186 0000 2026"
	}
	id := c.account.ID
	if id == "" {
		id = domain.AccountID(fmt.Sprintf("acc_%d", time.Now().UnixNano()))
	}
	palette := []string{"#2AABEE", "#8B5CF6", "#10B981", "#F59E0B", "#EC4899", "#06B6D4"}
	color := palette[int(time.Now().UnixNano())%len(palette)]
	return domain.AccountProfile{
		ID:           id,
		UserID:       time.Now().Unix(),
		FirstName:    "New",
		LastName:     "Account",
		Username:     fmt.Sprintf("tg_%d", time.Now().Unix()%10000),
		Phone:        phone,
		AvatarColor:  color,
		LastActiveAt: time.Now(),
		Connection:   domain.ConnConnected,
	}
}

// LogOut resets mock connection state.
func (c *Client) LogOut(_ context.Context) error {
	return c.Disconnect()
}

// LoadDialogs returns sorted mock dialogs.
func (c *Client) LoadDialogs(_ context.Context, limit int) ([]domain.Dialog, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]domain.Dialog(nil), c.dialogs...)
	sortDialogs(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// LoadHistory returns mock messages for a peer.
func (c *Client) LoadHistory(_ context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	msgs := c.messages[peer.String()]
	var filtered []domain.Message
	for _, m := range msgs {
		if offsetID > 0 && m.ID >= offsetID {
			continue
		}
		filtered = append(filtered, m)
	}
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return append([]domain.Message(nil), filtered...), nil
}

// SendMessage appends a message, updates dialog summary, and optionally emits a demo reply.
func (c *Client) SendMessage(_ context.Context, peer domain.PeerKey, text string, replyToID int64, randomID int64) (*domain.Message, error) {
	c.mu.Lock()
	c.nextMsgID++
	msg := domain.Message{
		ID:         c.nextMsgID,
		Peer:       peer,
		SenderID:   c.account.UserID,
		SenderName: c.account.DisplayName(),
		Outgoing:   true,
		Date:       time.Now(),
		ReplyToID:  replyToID,
		Text:       text,
		Status:     domain.StatusSent,
		RandomID:   randomID,
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], msg)
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].LastMessageID = msg.ID
			c.dialogs[i].LastMessageSender = c.account.DisplayName()
			c.dialogs[i].LastMessageText = text
			c.dialogs[i].LastMessageAt = msg.Date
			break
		}
	}
	autoReply := c.autoReply
	connected := c.connected
	c.mu.Unlock()

	if autoReply && connected && peer.Type != domain.PeerChannel {
		go c.simulateReply(peer, text)
	}
	return &msg, nil
}

func (c *Client) simulateReply(peer domain.PeerKey, incomingText string) {
	time.Sleep(700 * time.Millisecond)
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return
	}
	var sender string
	for _, d := range c.dialogs {
		if d.Peer == peer {
			sender = d.Title
			break
		}
	}
	if sender == "" || sender == "Saved Messages" {
		c.mu.Unlock()
		return
	}
	c.nextMsgID++
	reply := domain.Message{
		ID:         c.nextMsgID,
		Peer:       peer,
		SenderName: sender,
		Outgoing:   false,
		Date:       time.Now(),
		Text:       fmt.Sprintf("收到：「%s」 👍", incomingText),
		Status:     domain.StatusSent,
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], reply)
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].LastMessageID = reply.ID
			c.dialogs[i].LastMessageSender = sender
			c.dialogs[i].LastMessageText = reply.Text
			c.dialogs[i].LastMessageAt = reply.Date
			c.dialogs[i].UnreadCount++
			break
		}
	}
	c.mu.Unlock()

	c.emit(domain.Event{
		Kind:    domain.EventNewMessage,
		Peer:    peer,
		Message: &reply,
	})
}

// MarkRead clears unread count on the mock dialog.
func (c *Client) MarkRead(_ context.Context, peer domain.PeerKey, maxID int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].UnreadCount = 0
			if maxID > c.dialogs[i].ReadInboxMaxID {
				c.dialogs[i].ReadInboxMaxID = maxID
			}
			break
		}
	}
	return nil
}

func sortDialogs(ds []domain.Dialog) {
	slices.SortFunc(ds, func(a, b domain.Dialog) int {
		if a.IsPinned != b.IsPinned {
			if a.IsPinned {
				return -1
			}
			return 1
		}
		if a.IsPinned && b.IsPinned && a.PinnedOrder != b.PinnedOrder {
			if a.PinnedOrder < b.PinnedOrder {
				return -1
			}
			return 1
		}
		if a.LastMessageAt.After(b.LastMessageAt) {
			return -1
		}
		if a.LastMessageAt.Before(b.LastMessageAt) {
			return 1
		}
		return 0
	})
}
