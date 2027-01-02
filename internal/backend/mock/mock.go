package mock

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Annezx/TelegramGO/internal/audiox"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func demoVoiceWaveform() []byte {
	bars := []uint8{
		4, 7, 11, 18, 25, 29, 22, 14, 8, 5,
		9, 16, 24, 31, 28, 19, 12, 7, 10, 17,
		26, 30, 27, 21, 13, 6, 4, 11, 19, 25,
		28, 23, 15, 9, 6, 3,
	}
	return domain.PackWaveform(bars)
}

// SeedAccounts returns initial multi-account demo profiles for offline UI preview and tests.
func SeedAccounts() []domain.AccountProfile {
	now := time.Now()
	return []domain.AccountProfile{
		{
			ID:            "acc_work",
			UserID:        10001,
			FirstName:     "Alex",
			LastName:      "Chen",
			Username:      "alex_dev",
			Phone:         "+86 138 0013 8000",
			Bio:           "Go & Systems Engineer · Building TelegramGO",
			AvatarColor:   "#2AABEE",
			AvatarPhotoID: 990001,
			AvatarDCID:    5,
			AvatarFileKey: "avatar_self_10001_990001",
			LastUnread:    5,
			LastActiveAt:  now,
			Connection:    domain.ConnSleeping,
		},
		{
			ID:            "acc_personal",
			UserID:        10002,
			FirstName:     "Lin",
			LastName:      "Personal",
			Username:      "lin_life",
			Phone:         "+1 415 555 0199",
			Bio:           "Photography, coffee & open source",
			AvatarColor:   "#8B5CF6",
			AvatarPhotoID: 990002,
			AvatarDCID:    5,
			AvatarFileKey: "avatar_self_10002_990002",
			LastUnread:    2,
			LastActiveAt:  now.Add(-15 * time.Minute),
			Connection:    domain.ConnSleeping,
		},
	}
}

// Client is an in-memory multi-account mock implementation of backend.Backend.
type Client struct {
	mu             sync.Mutex
	account        domain.AccountProfile
	cache          *storage.AccountCache
	contacts       []domain.Contact
	dialogs        []domain.Dialog
	previewDialogs map[string]domain.Dialog
	messages       map[string][]domain.Message
	nextMsgID      int64
	onEvent        func(domain.Event)
	cancel         context.CancelFunc
	connected      bool
	syncDelay      time.Duration
	autoReply      bool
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
			existing.cache = cfg.Cache
			existing.mu.Unlock()
			return existing, nil
		}
		c := newMockClient(cfg.Account, cfg.Cache, opts...)
		instances[cfg.Account.ID] = c
		return c, nil
	}
}

func newMockClient(acc domain.AccountProfile, cache *storage.AccountCache, opts ...Option) *Client {
	c := &Client{
		account:        acc,
		cache:          cache,
		previewDialogs: make(map[string]domain.Dialog),
		messages:       make(map[string][]domain.Message),
		nextMsgID:      1000,
		syncDelay:      120 * time.Millisecond,
		autoReply:      true,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.seedData()
	c.seedContacts()
	return c
}

func makeEntity(text, sub string, typ domain.EntityType, extra ...string) domain.TextEntity {
	off, length, ok := domain.UTF16Offset(text, sub)
	if !ok {
		return domain.TextEntity{}
	}
	e := domain.TextEntity{Type: typ, Offset: off, Length: length}
	if len(extra) > 0 {
		if typ == domain.EntityPre {
			e.Language = extra[0]
		} else {
			e.URL = extra[0]
		}
	}
	return e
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
				AvatarPhotoID:     7002001,
				AvatarFileKey:     "mock_avatar_chat_2001_7002001",
				IsPinned:          true,
				PinnedOrder:       1,
				MemberCount:       12,
				LastMessageID:     106,
				LastMessageSender: "Maya",
				LastMessageText:   "[文件] TelegramGO_Milestone3_Architecture.md",
				LastMessageAt:     now.Add(-2 * time.Minute),
				UnreadCount:       3,
				ReadInboxMaxID:    102,
			},
			{
				Peer:            p2,
				Title:           "Egoist",
				Username:        "egoist",
				AvatarColor:     "#10B981",
				AvatarPhotoID:   7002002,
				AvatarFileKey:   "mock_avatar_user_2002_7002002",
				IsOnline:        true,
				LastMessageID:   204,
				LastMessageText: "试试 ui.RichText 渲染粗体、代码片段和链接，还能点开隐藏剧透。",
				LastMessageAt:   now.Add(-18 * time.Minute),
				UnreadCount:     2,
				ReadInboxMaxID:  202,
			},
			{
				Peer:            p3,
				Title:           "Go & MTProto 技术周刊",
				Username:        "go_mtproto_news",
				AvatarColor:     "#F59E0B",
				AvatarPhotoID:   7002003,
				AvatarFileKey:   "mock_avatar_channel_2003_7002003",
				IsBroadcast:     true,
				IsVerified:      true,
				MemberCount:     18420,
				LastMessageID:   302,
				LastMessageText: "pure-Go SQLite FTS5 + gotd/td 离线缓存实战指南",
				LastMessageAt:   now.Add(-2 * time.Hour),
				UnreadCount:     0,
			},
			{
				Peer:            p4,
				Title:           "Saved Messages",
				AvatarColor:     "#3B82F6",
				LastMessageID:   401,
				LastMessageText: "TODO: 测试拖拽图片发送、编辑消息与本地 SQLite FTS5 搜索",
				LastMessageAt:   now.Add(-6 * time.Hour),
				UnreadCount:     0,
			},
			demoBotDialog(now),
			{
				Peer:            domain.PeerKey{Type: domain.PeerChannel, ID: 2006},
				Title:           "开源社区存档通知",
				Username:        "oss_archive_log",
				AvatarColor:     "#64748B",
				FolderID:        domain.PeerFolderArchive,
				IsBroadcast:     true,
				IsMuted:         true,
				MemberCount:     3280,
				LastMessageID:   601,
				LastMessageText: "每周发布归档：v1.0.0-beta.15 变更记录已归档",
				LastMessageAt:   now.Add(-18 * time.Hour),
				UnreadCount:     0,
			},
		}
		c.messages[domain.PeerKey{Type: domain.PeerChannel, ID: 2006}.String()] = []domain.Message{
			{
				ID:         601,
				Peer:       domain.PeerKey{Type: domain.PeerChannel, ID: 2006},
				SenderName: "开源社区存档通知",
				Outgoing:   false,
				Date:       now.Add(-18 * time.Hour),
				Text:       "每周发布归档：v1.0.0-beta.15 变更记录已归档，右键会话可随时移出归档。",
				Status:     domain.StatusRead,
			},
		}

		richMsg := "🚀 Milestone 3 已上线：纯 Go SQLite FTS5、UTF-16 富文本实体（如 go test -race ）、点击链接 https://mygo.run 与 隐藏彩蛋剧透 ！"
		codeSnippet := "go tool mygo build -platform windows/amd64"
		codeMsg := "跨平台编译 Windows 客户端只需一行命令：\n" + codeSnippet

		kenjiPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2101}
		mayaPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2102}

		c.messages[p1.String()] = []domain.Message{
			{
				ID:                  101,
				Peer:                p1,
				SenderID:            kenjiPeer.ID,
				SenderPeer:          kenjiPeer,
				SenderName:          "Kenji",
				SenderAvatarColor:   "#8B5CF6",
				SenderAvatarPhotoID: 7002101,
				SenderAvatarFileKey: "avatar_user_2101_7002101",
				Outgoing:            false,
				Date:                now.Add(-45 * time.Minute),
				Text:                richMsg,
				Entities: []domain.TextEntity{
					makeEntity(richMsg, "Milestone 3", domain.EntityBold),
					makeEntity(richMsg, "go test -race", domain.EntityCode),
					makeEntity(richMsg, "https://mygo.run", domain.EntityURL, "https://mygo.run"),
					makeEntity(richMsg, "隐藏彩蛋剧透", domain.EntitySpoiler),
				},
				Status: domain.StatusRead,
			},
			{
				ID:         102,
				Peer:       p1,
				SenderID:   c.account.UserID,
				SenderPeer: domain.PeerKey{Type: domain.PeerUser, ID: c.account.UserID},
				SenderName: "Alex Chen",
				Outgoing:   true,
				Date:       now.Add(-30 * time.Minute),
				Text:       codeMsg,
				Entities: []domain.TextEntity{
					makeEntity(codeMsg, codeSnippet, domain.EntityPre, "bash"),
				},
				Status: domain.StatusRead,
			},
			{
				ID:                  104,
				Peer:                p1,
				SenderID:            mayaPeer.ID,
				SenderPeer:          mayaPeer,
				SenderName:          "Maya",
				SenderAvatarColor:   "#EC4899",
				SenderAvatarPhotoID: 7002102,
				SenderAvatarFileKey: "avatar_user_2102_7002102",
				Outgoing:            false,
				Date:                now.Add(-8 * time.Minute),
				Text:                "这是刚截的 GPU 渲染预览图，点开可进入大图灯箱：",
				Media: &domain.MediaAttachment{
					Kind:      domain.MediaPhoto,
					FileKey:   "mock_photo_ui_preview",
					FileID:    900104,
					FileName:  "telegramgo_preview.png",
					MimeType:  "image/png",
					SizeBytes: 128400,
					Width:     640,
					Height:    380,
					Caption:   "这是刚截的 GPU 渲染预览图，点开可进入大图灯箱：",
				},
				Status: domain.StatusSent,
			},
			{
				ID:                  105,
				Peer:                p1,
				SenderID:            kenjiPeer.ID,
				SenderPeer:          kenjiPeer,
				SenderName:          "Kenji",
				SenderAvatarColor:   "#8B5CF6",
				SenderAvatarPhotoID: 7002101,
				SenderAvatarFileKey: "avatar_user_2101_7002101",
				Outgoing:            false,
				Date:                now.Add(-5 * time.Minute),
				Text:                "录了一段 GPU 原生视频预览演示，点击可直接打开视频播放器：",
				Media: &domain.MediaAttachment{
					Kind:         domain.MediaVideo,
					IsDocument:   true,
					FileKey:      "mock_video_gpu_demo",
					FileID:       900105,
					ThumbSize:    "m",
					ThumbFileKey: "mock_video_thumb_105",
					FileName:     "telegramgo_gpu_demo.gif",
					MimeType:     "image/gif",
					SizeBytes:    186400,
					Width:        480,
					Height:       270,
					Duration:     2.4,
					Caption:      "录了一段 GPU 原生视频预览演示，点击可直接打开视频播放器：",
				},
				Status: domain.StatusSent,
			},
			{
				ID:                  106,
				Peer:                p1,
				SenderID:            mayaPeer.ID,
				SenderPeer:          mayaPeer,
				SenderName:          "Maya",
				SenderAvatarColor:   "#EC4899",
				SenderAvatarPhotoID: 7002102,
				SenderAvatarFileKey: "avatar_user_2102_7002102",
				Outgoing:            false,
				Date:                now.Add(-2 * time.Minute),
				Text:                "附上 Milestone 3 架构说明文档，支持一键下载并用系统程序打开。",
				Media: &domain.MediaAttachment{
					Kind:      domain.MediaDocument,
					FileKey:   "mock_doc_m3_arch",
					FileID:    900106,
					FileName:  "TelegramGO_Milestone3_Architecture.md",
					MimeType:  "text/markdown",
					SizeBytes: 4820,
					Caption:   "附上 Milestone 3 架构说明文档，支持一键下载并用系统程序打开。",
				},
				Status: domain.StatusSent,
			},
		}
		c.messages[p2.String()] = []domain.Message{
			{ID: 201, Peer: p2, SenderName: "Alex Chen", Outgoing: true, Date: now.Add(-40 * time.Minute), Text: "MyGo 1.0 的 RichText + DecodeBitmapScaled 写富媒体气泡太顺手了。", Status: domain.StatusRead},
			{ID: 202, Peer: p2, SenderName: "Egoist", Outgoing: false, Date: now.Add(-25 * time.Minute), Text: "记得对解码后的位图做 LRU 上限控制，切号也能秒回收内存。", Status: domain.StatusRead},
			{ID: 203, Peer: p2, SenderName: "Egoist", Outgoing: false, Date: now.Add(-18 * time.Minute), Text: "试试 ui.RichText 渲染粗体、代码片段和链接，还能点开隐藏剧透。", Status: domain.StatusSent},
			{
				ID:         204,
				Peer:       p2,
				SenderName: "Egoist",
				Outgoing:   false,
				Date:       now.Add(-14 * time.Minute),
				Status:     domain.StatusSent,
				Media: &domain.MediaAttachment{
					Kind:       domain.MediaVoice,
					IsDocument: true,
					FileKey:    "mock_voice_egoist_204",
					FileName:   "voice_egoist.ogg",
					MimeType:   "audio/ogg",
					SizeBytes:  13420,
					Duration:   3.2,
					Waveform:   demoVoiceWaveform(),
				},
			},
		}
		c.messages[p3.String()] = []domain.Message{
			{ID: 301, Peer: p3, SenderName: "Go & MTProto 技术周刊", Outgoing: false, Date: now.Add(-5 * time.Hour), Text: "本期聚焦：纯 Go SQLite FTS5 + gotd/td 离线缓存与分片媒体传输。", Status: domain.StatusRead},
			{ID: 302, Peer: p3, SenderName: "Go & MTProto 技术周刊", Outgoing: false, Date: now.Add(-2 * time.Hour), Text: "pure-Go SQLite FTS5 + gotd/td 离线缓存实战指南", Status: domain.StatusRead},
		}
		c.messages[p4.String()] = []domain.Message{
			{ID: 401, Peer: p4, SenderName: "Alex Chen", Outgoing: true, Date: now.Add(-6 * time.Hour), Text: "TODO: 测试拖拽图片发送、编辑消息与本地 SQLite FTS5 搜索", Status: domain.StatusRead},
		}
		botPeer := domain.PeerKey{Type: domain.PeerUser, ID: demoBotPeerID}
		c.messages[botPeer.String()] = demoBotMessages(now)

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
				AvatarPhotoID:   7003001,
				AvatarFileKey:   "mock_avatar_user_3001_7003001",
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
				IsBroadcast:     true,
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
			{ID: 601, Peer: p2, SenderID: c.account.UserID, SenderPeer: domain.PeerKey{Type: domain.PeerUser, ID: c.account.UserID}, SenderName: "Lin Personal", Outgoing: true, Date: now.Add(-90 * time.Minute), Text: "这周打算去哪家店？", Status: domain.StatusRead},
			{ID: 602, Peer: p2, SenderID: 3101, SenderPeer: domain.PeerKey{Type: domain.PeerUser, ID: 3101}, SenderName: "Taro", SenderAvatarColor: "#F59E0B", Outgoing: false, Date: now.Add(-1 * time.Hour), Text: "新开的手冲店在静安寺附近，周六下午两点集合！", Status: domain.StatusRead},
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
	c.emit(domain.Event{Kind: domain.EventDialogFiltersSynced, DialogFilters: domain.DefaultDialogFilters()})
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
func (c *Client) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (bool, string, *domain.AccountProfile, error) {
	tokenURL := fmt.Sprintf("tg://login?token=demo_%d", time.Now().Unix())
	if onToken != nil {
		onToken(tokenURL, time.Now().Add(30*time.Second))
	}
	select {
	case <-ctx.Done():
		return false, "", nil, ctx.Err()
	case <-time.After(2 * time.Second):
	}
	profile := c.buildSignedInProfile("+86 186 0000 2026")
	return false, "", &profile, nil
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
	uid := time.Now().Unix()
	photoID := uid*10 + 7
	return domain.AccountProfile{
		ID:            id,
		UserID:        uid,
		FirstName:     "New",
		LastName:      "Account",
		Username:      fmt.Sprintf("tg_%d", uid%10000),
		Phone:         phone,
		AvatarColor:   color,
		AvatarPhotoID: photoID,
		AvatarDCID:    5,
		AvatarFileKey: fmt.Sprintf("avatar_self_%d_%d", uid, photoID),
		LastActiveAt:  time.Now(),
		Connection:    domain.ConnConnected,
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
func (c *Client) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	return c.LoadHistoryWithOffset(ctx, peer, offsetID, 0, limit)
}

// LoadHistoryWithOffset mirrors MTProto messages.getHistory OffsetID + AddOffset pagination semantics.
func (c *Client) LoadHistoryWithOffset(_ context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	msgs := c.messages[peer.String()]
	if len(msgs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 40
	}

	// Build descending view (newest first), matching MTProto messages.getHistory.
	desc := make([]domain.Message, len(msgs))
	for i := range msgs {
		desc[i] = msgs[len(msgs)-1-i]
	}

	start := 0
	if offsetID > 0 {
		start = len(desc)
		for i, m := range desc {
			if m.ID < offsetID {
				start = i
				break
			}
		}
	}
	start += addOffset
	if start < 0 {
		start = 0
	}
	if start >= len(desc) {
		return nil, nil
	}
	end := start + limit
	if end > len(desc) {
		end = len(desc)
	}
	chunk := desc[start:end]
	out := make([]domain.Message, len(chunk))
	for i := range chunk {
		out[i] = chunk[len(chunk)-1-i]
	}
	return out, nil
}

// SendMessage appends a message, updates dialog summary, and optionally emits a demo reply + read receipt.
func (c *Client) SendMessage(_ context.Context, peer domain.PeerKey, text string, replyToID int64, randomID int64) (*domain.Message, error) {
	c.mu.Lock()
	if prev, ok := c.previewDialogs[peer.String()]; ok && prev.NotJoined {
		c.mu.Unlock()
		return nil, errors.New("rpc error code 400: CHAT_GUEST_SEND_FORBIDDEN")
	}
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
	c.refreshDialogSummaryLocked(peer)
	autoReply := c.autoReply
	connected := c.connected
	c.mu.Unlock()

	if connected && peer.Type == domain.PeerUser && peer.ID == demoBotPeerID {
		go c.emitDemoBotReply(peer, text)
	} else if autoReply && connected && peer.Type != domain.PeerChannel {
		go c.simulateReply(peer, msg.ID, text)
	}
	return &msg, nil
}

// EditMessage modifies an existing mock message's text and edit timestamp.
func (c *Client) EditMessage(_ context.Context, peer domain.PeerKey, msgID int64, text string) (*domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	msgs := c.messages[peer.String()]
	for i := range msgs {
		if msgs[i].ID == msgID {
			msgs[i].Text = text
			msgs[i].EditDate = time.Now()
			c.messages[peer.String()] = msgs
			c.refreshDialogSummaryLocked(peer)
			cp := msgs[i]
			return &cp, nil
		}
	}
	return nil, errors.New("消息不存在")
}

// DeleteMessages deletes matching messages from the mock peer.
func (c *Client) DeleteMessages(_ context.Context, peer domain.PeerKey, msgIDs []int64, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	idSet := make(map[int64]bool, len(msgIDs))
	for _, id := range msgIDs {
		idSet[id] = true
	}
	msgs := c.messages[peer.String()]
	kept := make([]domain.Message, 0, len(msgs))
	for _, m := range msgs {
		if !idSet[m.ID] {
			kept = append(kept, m)
		}
	}
	c.messages[peer.String()] = kept
	c.refreshDialogSummaryLocked(peer)
	return nil
}

// SendMedia simulates uploading a local image or file in mock mode.
func (c *Client) SendMedia(_ context.Context, peer domain.PeerKey, filePath string, caption string, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if onProgress != nil {
		onProgress(0.35)
		if c.syncDelay > 0 {
			time.Sleep(c.syncDelay / 2)
		}
		onProgress(0.8)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	baseName := filepath.Base(filePath)
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	kind := domain.MediaDocument
	isDoc := true
	animated := false
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp":
		kind = domain.MediaPhoto
		isDoc = false
	case ".gif":
		kind = domain.MediaVideo
		animated = true
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi":
		kind = domain.MediaVideo
	}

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
		Text:       caption,
		Status:     domain.StatusSent,
		RandomID:   randomID,
		Media: &domain.MediaAttachment{
			Kind:       kind,
			IsDocument: isDoc,
			Animated:   animated,
			FileKey:    fmt.Sprintf("mock_upload_%d_%s", c.nextMsgID, baseName),
			FileName:   baseName,
			MimeType:   mimeType,
			SizeBytes:  stat.Size(),
			LocalPath:  filePath,
			Caption:    caption,
			Progress:   1,
		},
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], msg)
	c.refreshDialogSummaryLocked(peer)
	c.mu.Unlock()

	if onProgress != nil {
		onProgress(1)
	}
	return &msg, nil
}

// SendVoice simulates uploading a recorded Ogg Opus voice message in mock mode.
func (c *Client) SendVoice(_ context.Context, peer domain.PeerKey, filePath string, durationSec float64, waveform []byte, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if onProgress != nil {
		onProgress(0.45)
		if c.syncDelay > 0 {
			time.Sleep(c.syncDelay / 2)
		}
		onProgress(0.9)
	}
	baseName := filepath.Base(filePath)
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
		Status:     domain.StatusSent,
		RandomID:   randomID,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaVoice,
			IsDocument: true,
			FileKey:    fmt.Sprintf("mock_voice_upload_%d_%s", c.nextMsgID, baseName),
			FileName:   baseName,
			MimeType:   "audio/ogg",
			SizeBytes:  stat.Size(),
			Duration:   durationSec,
			Waveform:   append([]byte(nil), waveform...),
			LocalPath:  filePath,
			Progress:   1,
		},
	}
	c.messages[peer.String()] = append(c.messages[peer.String()], msg)
	c.refreshDialogSummaryLocked(peer)
	c.mu.Unlock()

	if onProgress != nil {
		onProgress(1)
	}
	return &msg, nil
}

// DownloadMedia generates a real demo PNG image, animated video clip, Ogg Opus voice note, or sample document at destPath.
func (c *Client) DownloadMedia(_ context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}
	if onProgress != nil {
		onProgress(0.25)
	}
	if c.syncDelay > 0 {
		time.Sleep(c.syncDelay / 2)
	}
	if onProgress != nil {
		onProgress(0.7)
	}

	switch media.Kind {
	case domain.MediaPhoto:
		if err := writeDemoPNG(destPath, 640, 380); err != nil {
			return "", err
		}
	case domain.MediaVideo:
		if err := writeDemoAnimatedGIF(destPath, 320, 180, 24); err != nil {
			return "", err
		}
	case domain.MediaVoice:
		if _, _, err := audiox.SynthesizeDemoVoiceOgg(destPath); err != nil {
			return "", err
		}
	default:
		sample := "# TelegramGO Milestone 3\n\n- Pure-Go SQLite + FTS5 local offline cache\n- UTF-16 rich text entities\n- Media upload/download with LRU cache & drag-and-drop\n"
		if err := os.WriteFile(destPath, []byte(sample), 0o600); err != nil {
			return "", err
		}
	}

	if onProgress != nil {
		onProgress(1)
	}
	return destPath, nil
}

// DownloadThumbnail generates a crisp 16:9 poster preview frame for mock video/photo attachments.
func (c *Client) DownloadThumbnail(_ context.Context, media domain.MediaAttachment, destPath string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}
	if media.Kind == domain.MediaVideo {
		if err := writeDemoVideoPosterPNG(destPath, 480, 270); err != nil {
			return "", err
		}
		return destPath, nil
	}
	if err := writeDemoPNG(destPath, 480, 300); err != nil {
		return "", err
	}
	return destPath, nil
}

// DownloadPeerAvatar generates a crisp deterministic square avatar PNG for offline demo dialogs.
func (c *Client) DownloadPeerAvatar(_ context.Context, peer domain.PeerKey, photoID int64, _ int, destPath string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}
	if err := writeDemoAvatarPNG(destPath, peer.ID^photoID, 96); err != nil {
		return "", err
	}
	return destPath, nil
}

func writeDemoAvatarPNG(path string, seed int64, size int) error {
	palettes := [][2]color.RGBA{
		{{R: 14, G: 165, B: 233, A: 255}, {R: 37, G: 99, B: 235, A: 255}},
		{{R: 16, G: 185, B: 129, A: 255}, {R: 5, G: 150, B: 105, A: 255}},
		{{R: 245, G: 158, B: 11, A: 255}, {R: 234, G: 88, B: 12, A: 255}},
		{{R: 236, G: 72, B: 153, A: 255}, {R: 168, G: 85, B: 247, A: 255}},
		{{R: 99, G: 102, B: 241, A: 255}, {R: 14, G: 165, B: 233, A: 255}},
	}
	idx := int(seed)
	if idx < 0 {
		idx = -idx
	}
	pair := palettes[idx%len(palettes)]
	c1, c2 := pair[0], pair[1]

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	half := float64(size) / 2
	for y := 0; y < size; y++ {
		ty := float64(y) / float64(size-1)
		for x := 0; x < size; x++ {
			tx := float64(x) / float64(size-1)
			t := (tx + ty) / 2
			r := uint8(float64(c1.R)*(1-t) + float64(c2.R)*t)
			g := uint8(float64(c1.G)*(1-t) + float64(c2.G)*t)
			b := uint8(float64(c1.B)*(1-t) + float64(c2.B)*t)

			// Crisp stylized silhouette / geometric highlight so it visibly reads as an avatar image.
			dx := float64(x) - half
			dyHead := float64(y) - half*0.76
			dyBody := float64(y) - half*1.58
			inHead := dx*dx+dyHead*dyHead <= (half*0.30)*(half*0.30)
			inBody := dx*dx/(half*0.56*half*0.56)+dyBody*dyBody/(half*0.48*half*0.48) <= 1.0
			if inHead || inBody {
				img.SetRGBA(x, y, color.RGBA{R: 248, G: 250, B: 252, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func writeDemoPNG(path string, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h-1)
		r := uint8(24 + t*22)
		g := uint8(130 + t*52)
		b := uint8(215 + t*28)
		for x := 0; x < w; x++ {
			// Subtle diagonal highlight stripe for crisp visual card look.
			if (x+y)%96 < 12 {
				img.SetRGBA(x, y, color.RGBA{R: r + 14, G: g + 14, B: min(255, b+10), A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	// Draw a crisp white center card emblem.
	for y := h/2 - 55; y <= h/2+55; y++ {
		for x := w/2 - 120; x <= w/2+120; x++ {
			dx := float64(x - w/2)
			dy := float64(y - h/2)
			if dx*dx/(120*120)+dy*dy/(55*55) <= 1.0 {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 245})
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func writeDemoVideoPosterPNG(path string, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		ty := float64(y) / float64(h-1)
		for x := 0; x < w; x++ {
			tx := float64(x) / float64(w-1)
			// Cinema midnight gradient with cyan/indigo studio glow.
			r := uint8(14 + tx*26 + ty*18)
			g := uint8(24 + tx*54 + (1-ty)*28)
			b := uint8(48 + tx*95 + ty*42)
			// Glowing wave ribbon across the center.
			waveY := float64(h)*0.52 + math.Sin(tx*math.Pi*3.0)*float64(h)*0.14
			dist := math.Abs(float64(y) - waveY)
			if dist < 24 {
				glow := 1.0 - dist/24.0
				r = uint8(min(255, int(r)+int(glow*40)))
				g = uint8(min(255, int(g)+int(glow*135)))
				b = uint8(min(255, int(b)+int(glow*180)))
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func writeDemoAnimatedGIF(path string, w, h, frames int) error {
	pal := color.Palette{
		color.RGBA{R: 13, G: 22, B: 38, A: 255},    // 0: deep night
		color.RGBA{R: 20, G: 36, B: 62, A: 255},    // 1: slate navy
		color.RGBA{R: 30, G: 58, B: 96, A: 255},    // 2: ocean mid
		color.RGBA{R: 42, G: 171, B: 238, A: 255},  // 3: telegram cyan
		color.RGBA{R: 99, G: 102, B: 241, A: 255},  // 4: indigo glow
		color.RGBA{R: 165, G: 243, B: 252, A: 255}, // 5: bright highlight
		color.RGBA{R: 255, G: 255, B: 255, A: 255}, // 6: crisp white
	}
	anim := &gif.GIF{
		Image: make([]*image.Paletted, frames),
		Delay: make([]int, frames),
	}
	for fi := 0; fi < frames; fi++ {
		phase := float64(fi) / float64(frames) * 2 * math.Pi
		frame := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		orbX := float64(w) * (0.2 + 0.6*(0.5+0.5*math.Sin(phase)))
		orbY := float64(h) * (0.5 + 0.18*math.Cos(phase*2))
		for y := 0; y < h; y++ {
			bgIdx := uint8(0)
			if y > h/3 && y < 2*h/3 {
				bgIdx = 1
			}
			for x := 0; x < w; x++ {
				idx := bgIdx
				tx := float64(x) / float64(w)
				waveY := float64(h)*0.52 + math.Sin(tx*math.Pi*3+phase)*float64(h)*0.16
				if math.Abs(float64(y)-waveY) < 6 {
					idx = 3
				} else if math.Abs(float64(y)-waveY) < 14 {
					idx = 2
				}
				dx := float64(x) - orbX
				dy := float64(y) - orbY
				d2 := dx*dx + dy*dy
				if d2 < 12*12 {
					idx = 6
				} else if d2 < 24*24 {
					idx = 5
				} else if d2 < 38*38 {
					idx = 4
				}
				frame.SetColorIndex(x, y, idx)
			}
		}
		anim.Image[fi] = frame
		anim.Delay[fi] = 10 // 100ms per frame -> 2.4s smooth loop
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return gif.EncodeAll(f, anim)
}

func (c *Client) simulateReply(peer domain.PeerKey, sentID int64, incomingText string) {
	time.Sleep(400 * time.Millisecond)
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	// Emit outbox read receipt first so ✓ upgrades to ✓✓.
	c.emit(domain.Event{
		Kind:      domain.EventOutboxRead,
		Peer:      peer,
		MaxReadID: sentID,
	})

	time.Sleep(400 * time.Millisecond)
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
	c.refreshDialogSummaryLocked(peer)
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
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

func (c *Client) refreshDialogSummaryLocked(peer domain.PeerKey) {
	msgs := c.messages[peer.String()]
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			if len(msgs) == 0 {
				c.dialogs[i].LastMessageText = ""
				c.dialogs[i].LastMessageID = 0
				return
			}
			last := msgs[len(msgs)-1]
			c.dialogs[i].LastMessageID = last.ID
			c.dialogs[i].LastMessageSender = last.SenderName
			c.dialogs[i].LastMessageAt = last.Date
			if last.Text != "" {
				c.dialogs[i].LastMessageText = last.Text
			} else if last.Media != nil {
				if last.Media.Kind == domain.MediaVoice {
					c.dialogs[i].LastMessageText = "[语音消息]"
				} else {
					c.dialogs[i].LastMessageText = "[" + last.Media.FileName + "]"
				}
			}
			return
		}
	}
}

// MarkRead clears unread count and manual unread mark on the mock dialog.
func (c *Client) MarkRead(_ context.Context, peer domain.PeerKey, maxID int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].UnreadCount = 0
			c.dialogs[i].UnreadMark = false
			if maxID > c.dialogs[i].ReadInboxMaxID {
				c.dialogs[i].ReadInboxMaxID = maxID
			}
			break
		}
	}
	return nil
}

// LoadDialogFilters returns default macOS Telegram-style folder tabs for mock mode.
func (c *Client) LoadDialogFilters(_ context.Context) ([]domain.DialogFilter, error) {
	return domain.DefaultDialogFilters(), nil
}

// SetDialogArchived moves a mock dialog between main (0) and archive (1) folders.
func (c *Client) SetDialogArchived(_ context.Context, peer domain.PeerKey, archived bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	folderID := domain.PeerFolderMain
	if archived {
		folderID = domain.PeerFolderArchive
	}
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].FolderID = folderID
			if archived {
				c.dialogs[i].IsPinned = false
				c.dialogs[i].PinnedOrder = 0
			}
			break
		}
	}
	return nil
}

// ToggleDialogPin updates the pinned state of a mock dialog.
func (c *Client) ToggleDialogPin(_ context.Context, peer domain.PeerKey, pinned bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	maxOrder := 0
	for _, d := range c.dialogs {
		if d.IsPinned && d.PinnedOrder > maxOrder {
			maxOrder = d.PinnedOrder
		}
	}
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].IsPinned = pinned
			if pinned {
				c.dialogs[i].PinnedOrder = maxOrder + 1
			} else {
				c.dialogs[i].PinnedOrder = 0
			}
			break
		}
	}
	return nil
}

// SetDialogMuted updates the muted notification flag of a mock dialog.
func (c *Client) SetDialogMuted(_ context.Context, peer domain.PeerKey, muted bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].IsMuted = muted
			break
		}
	}
	return nil
}

// MarkDialogUnread toggles the manual unread marker of a mock dialog.
func (c *Client) MarkDialogUnread(_ context.Context, peer domain.PeerKey, unread bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.dialogs {
		if c.dialogs[i].Peer == peer {
			c.dialogs[i].UnreadMark = unread
			if !unread {
				c.dialogs[i].UnreadCount = 0
			}
			break
		}
	}
	return nil
}

// ClearDialogHistory empties cached messages in a mock dialog while retaining the dialog row.
func (c *Client) ClearDialogHistory(_ context.Context, peer domain.PeerKey, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.messages, peer.String())
	c.refreshDialogSummaryLocked(peer)
	return nil
}

// DeleteOrLeaveDialog removes a mock dialog and its messages.
func (c *Client) DeleteOrLeaveDialog(_ context.Context, peer domain.PeerKey, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.messages, peer.String())
	c.dialogs = slices.DeleteFunc(c.dialogs, func(d domain.Dialog) bool {
		return d.Peer == peer
	})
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
