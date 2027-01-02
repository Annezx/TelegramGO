package app_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type spyNotificationService struct {
	mu          sync.Mutex
	supported   bool
	notifyErr   error
	notified    []app.SystemNotification
	removed     []string
	cleared     int
	badgeCounts []int
}

var _ app.NotificationService = (*spyNotificationService)(nil)

func newSpyNotificationService() *spyNotificationService {
	return &spyNotificationService{supported: true}
}

func (s *spyNotificationService) Supported() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.supported
}

func (s *spyNotificationService) Notify(_ context.Context, n app.SystemNotification) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notified = append(s.notified, n)
	return s.notifyErr
}

func (s *spyNotificationService) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, id)
}

func (s *spyNotificationService) ClearAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleared++
}

func (s *spyNotificationService) SetBadgeCount(count int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.badgeCounts = append(s.badgeCounts, count)
}

func (s *spyNotificationService) NotifiedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.notified)
}

func (s *spyNotificationService) LastNotification() (app.SystemNotification, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notified) == 0 {
		return app.SystemNotification{}, false
	}
	return s.notified[len(s.notified)-1], true
}

func (s *spyNotificationService) RemovedContains(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.removed {
		if got == id {
			return true
		}
	}
	return false
}

func (s *spyNotificationService) ClearedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cleared
}

func (s *spyNotificationService) LastBadgeCount() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.badgeCounts) == 0 {
		return 0, false
	}
	return s.badgeCounts[len(s.badgeCounts)-1], true
}

type eventInjectBackend struct {
	backend.Backend
	mu     sync.Mutex
	onEv   func(domain.Event)
	accID  domain.AccountID
}

func (b *eventInjectBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	b.mu.Lock()
	b.onEv = onEvent
	b.mu.Unlock()
	return b.Backend.Connect(ctx, onEvent)
}

func (b *eventInjectBackend) InjectNewMessage(msg domain.Message) {
	b.mu.Lock()
	cb := b.onEv
	accID := b.accID
	b.mu.Unlock()
	if cb != nil {
		cp := msg
		cb(domain.Event{
			AccountID: accID,
			Kind:      domain.EventNewMessage,
			Peer:      msg.Peer,
			Message:   &cp,
		})
	}
}

func makeTinyTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 42, G: 171, B: 238, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestNotificationConfigDefaultsAndLegacyUpgrade(t *testing.T) {
	dataDir := t.TempDir()
	// Simulate an existing accounts.json written before system notifications existed.
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	legacyJSON := `{"active_account_id":"acc_1","accounts":[],"close_to_tray":true}`
	if err := os.WriteFile(filepath.Join(dataDir, "accounts.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy accounts.json: %v", err)
	}

	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	snap := reg.Snapshot()
	if !snap.CloseToTray {
		t.Fatalf("expected legacy CloseToTray=true preserved")
	}
	if !snap.NotificationsEnabled || !snap.NotificationPreview || !snap.NotificationSound || !snap.NotificationBadge {
		t.Fatalf("expected notification settings to default true on upgrade, got %+v", snap)
	}

	// Explicitly turning them off must persist false across restart.
	if err := reg.Update(func(c *storage.GlobalConfig) {
		c.NotificationsEnabled = false
		c.NotificationPreview = false
		c.NotificationSound = false
		c.NotificationBadge = false
	}); err != nil {
		t.Fatalf("update registry: %v", err)
	}

	reopened, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("reopen registry: %v", err)
	}
	snap2 := reopened.Snapshot()
	if snap2.NotificationsEnabled || snap2.NotificationPreview || snap2.NotificationSound || snap2.NotificationBadge {
		t.Fatalf("expected explicitly disabled notification settings to persist false, got %+v", snap2)
	}
}

func TestSystemNotificationsFilteringFormattingClickAndBadge(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	var (
		bMu      sync.Mutex
		backends = make(map[domain.AccountID]*eventInjectBackend)
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		inner, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		wrapped := &eventInjectBackend{Backend: inner, accID: cfg.Account.ID}
		bMu.Lock()
		backends[cfg.Account.ID] = wrapped
		bMu.Unlock()
		return wrapped, nil
	}

	disp := newQueueDispatcher()
	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	winSpy := &spyTrayWindowController{}
	notifSpy := newSpyNotificationService()
	mgr.SetWindowController(winSpy)
	mgr.SetNotificationService(notifSpy)

	mgr.Start()
	waitUntil(t, disp, 3*time.Second, func() bool {
		return len(mgr.State.Dialogs.Peek()) >= 4 && !mgr.State.ActivePeer.Peek().IsZero()
	}, "initial dialogs synced")

	activeAcc := mgr.State.ActiveAccountID.Peek()
	bMu.Lock()
	activeBackend := backends[activeAcc]
	bMu.Unlock()
	if activeBackend == nil {
		t.Fatalf("expected active backend for %q", activeAcc)
	}

	dialogs := mgr.State.Dialogs.Peek()
	var (
		groupPeer   domain.PeerKey
		dmPeer      domain.PeerKey
		channelPeer domain.PeerKey
	)
	for _, d := range dialogs {
		if d.IsArchived() {
			continue
		}
		switch {
		case d.IsGroup() && groupPeer.IsZero():
			groupPeer = d.Peer
		case d.Peer.Type == domain.PeerUser && !d.IsBot && dmPeer.IsZero():
			dmPeer = d.Peer
		case d.IsChannel() && channelPeer.IsZero():
			channelPeer = d.Peer
		}
	}
	if groupPeer.IsZero() || dmPeer.IsZero() {
		t.Fatalf("expected seeded group and dm peers, got dialogs=%+v", dialogs)
	}

	// Ensure initial badge count was synced from unmuted unread dialogs.
	if badge, ok := notifSpy.LastBadgeCount(); !ok || badge <= 0 {
		t.Fatalf("expected positive initial badge count, got badge=%d ok=%v", badge, ok)
	}

	// 1. Focus window on groupPeer -> incoming message in active peer must be SUPPRESSED.
	mgr.SelectPeer(groupPeer)
	disp.Drain()
	mgr.SetWindowForeground(true)

	activeBackend.InjectNewMessage(domain.Message{
		ID:         70001,
		Peer:       groupPeer,
		SenderID:   2102,
		SenderName: "Maya",
		Outgoing:   false,
		Date:       time.Now(),
		Text:       "前台当前会话不应弹窗",
		Status:     domain.StatusSent,
	})
	disp.Drain()
	time.Sleep(50 * time.Millisecond)
	if notifSpy.NotifiedCount() != 0 {
		t.Fatalf("expected foreground active peer message suppressed, got %d notifications", notifSpy.NotifiedCount())
	}

	// 2. While still foreground on groupPeer, incoming DM in dmPeer (different chat) MUST notify!
	avatarFile := filepath.Join(dataDir, "avatar_test.png")
	if err := os.WriteFile(avatarFile, makeTinyTestPNG(t), 0o600); err != nil {
		t.Fatalf("write avatar png: %v", err)
	}
	activeBackend.InjectNewMessage(domain.Message{
		ID:                    70002,
		Peer:                  dmPeer,
		SenderID:              dmPeer.ID,
		SenderName:            "Egoist",
		SenderAvatarLocalPath: avatarFile,
		Outgoing:              false,
		Date:                  time.Now(),
		Text:                  "  你好，新版本准备好了吗？\n请查收  ",
		Status:                domain.StatusSent,
	})
	waitUntil(t, disp, 2*time.Second, func() bool {
		return notifSpy.NotifiedCount() == 1
	}, "DM notification while viewing another peer")

	n1, _ := notifSpy.LastNotification()
	if n1.Peer != dmPeer || n1.AccountID != activeAcc {
		t.Fatalf("unexpected notification target: %+v", n1)
	}
	if n1.Subtitle != "" || n1.Body != "你好，新版本准备好了吗？ 请查收" {
		t.Fatalf("unexpected DM notification formatting: subtitle=%q body=%q", n1.Subtitle, n1.Body)
	}
	if n1.Silent {
		t.Fatalf("expected notification sound enabled (Silent=false)")
	}
	if len(n1.Image) == 0 {
		t.Fatalf("expected cached PNG avatar image attached to notification")
	}

	// 3. Duplicate message ID must not emit a duplicate notification.
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70002,
		Peer:       dmPeer,
		SenderID:   dmPeer.ID,
		SenderName: "Egoist",
		Outgoing:   false,
		Date:       time.Now(),
		Text:       "duplicate",
		Status:     domain.StatusSent,
	})
	disp.Drain()
	time.Sleep(40 * time.Millisecond)
	if notifSpy.NotifiedCount() != 1 {
		t.Fatalf("expected duplicate msg ID ignored, got count=%d", notifSpy.NotifiedCount())
	}

	// 4. Outgoing messages must never trigger notifications.
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70003,
		Peer:       dmPeer,
		Outgoing:   true,
		Date:       time.Now(),
		Text:       "我自己发出的消息",
		Status:     domain.StatusSent,
	})
	disp.Drain()
	time.Sleep(40 * time.Millisecond)
	if notifSpy.NotifiedCount() != 1 {
		t.Fatalf("expected outgoing message suppressed, got count=%d", notifSpy.NotifiedCount())
	}

	// 5. Window goes to background/tray -> incoming group media message in active groupPeer MUST notify with Subtitle=SenderName!
	mgr.SetWindowForeground(false)
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70004,
		Peer:       groupPeer,
		SenderID:   2102,
		SenderName: "Maya",
		Outgoing:   false,
		Silent:     true, // Telegram silent message -> Silent=true on OS notification
		Date:       time.Now(),
		Text:       "设计稿更新",
		Media: &domain.MediaAttachment{
			Kind:     domain.MediaPhoto,
			FileName: "design.png",
		},
		Status: domain.StatusSent,
	})
	waitUntil(t, disp, 2*time.Second, func() bool {
		return notifSpy.NotifiedCount() == 2
	}, "background group media notification")

	n2, _ := notifSpy.LastNotification()
	if n2.Subtitle != "Maya" || n2.Body != "[图片] 设计稿更新" {
		t.Fatalf("unexpected group notification formatting: title=%q subtitle=%q body=%q", n2.Title, n2.Subtitle, n2.Body)
	}
	if !n2.Silent {
		t.Fatalf("expected Telegram silent message to set Silent=true")
	}

	// 6. Privacy mode (preview off) + sound off.
	mgr.SetNotificationPreview(false)
	mgr.SetNotificationSound(false)
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70005,
		Peer:       groupPeer,
		SenderID:   2101,
		SenderName: "Kenji",
		Outgoing:   false,
		Date:       time.Now(),
		Text:       "机密内容不应该暴露",
		Status:     domain.StatusSent,
	})
	waitUntil(t, disp, 2*time.Second, func() bool {
		return notifSpy.NotifiedCount() == 3
	}, "privacy masked notification")

	n3, _ := notifSpy.LastNotification()
	if n3.Subtitle != "" || n3.Body != "收到一条新消息" || !n3.Silent {
		t.Fatalf("expected privacy placeholder & silent sound, got subtitle=%q body=%q silent=%v", n3.Subtitle, n3.Body, n3.Silent)
	}
	mgr.SetNotificationPreview(true)
	mgr.SetNotificationSound(true)

	// 7. Muted dialog must be suppressed.
	mgr.ToggleDialogMute(dmPeer)
	disp.Drain()
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70006,
		Peer:       dmPeer,
		SenderName: "Egoist",
		Outgoing:   false,
		Date:       time.Now(),
		Text:       "静音会话消息",
		Status:     domain.StatusSent,
	})
	disp.Drain()
	time.Sleep(40 * time.Millisecond)
	if notifSpy.NotifiedCount() != 3 {
		t.Fatalf("expected muted dialog suppressed, got count=%d", notifSpy.NotifiedCount())
	}
	mgr.ToggleDialogMute(dmPeer)
	disp.Drain()

	// 8. Archived dialog must be suppressed.
	if !channelPeer.IsZero() {
		mgr.SetDialogArchived(channelPeer, true)
		disp.Drain()
		activeBackend.InjectNewMessage(domain.Message{
			ID:         70007,
			Peer:       channelPeer,
			SenderName: "News",
			Outgoing:   false,
			Date:       time.Now(),
			Text:       "归档频道消息",
			Status:     domain.StatusSent,
		})
		disp.Drain()
		time.Sleep(40 * time.Millisecond)
		if notifSpy.NotifiedCount() != 3 {
			t.Fatalf("expected archived dialog suppressed, got count=%d", notifSpy.NotifiedCount())
		}
		mgr.SetDialogArchived(channelPeer, false)
		disp.Drain()
	}

	// 9. Clicking DM notification restores window, closes Settings, switches back to Chats, removes toast, and opens dmPeer!
	mgr.State.ShowSettings.Set(true)
	mgr.SetSidebarTab(domain.SidebarTabContacts)
	disp.Drain()
	mgr.HandleNotificationClick(n1.ID)
	disp.Drain()
	if winSpy.restored != 1 {
		t.Fatalf("expected RestoreFromTray called on notification click, got restored=%d", winSpy.restored)
	}
	if mgr.State.ShowSettings.Peek() {
		t.Fatalf("expected Settings dialog dismissed on notification click")
	}
	if mgr.State.SidebarTab.Peek() != domain.SidebarTabChats {
		t.Fatalf("expected SidebarTabChats selected on notification click, got %v", mgr.State.SidebarTab.Peek())
	}
	if mgr.State.ActivePeer.Peek() != dmPeer {
		t.Fatalf("expected ActivePeer=%v after clicking DM notification, got %v", dmPeer, mgr.State.ActivePeer.Peek())
	}
	if !notifSpy.RemovedContains(n1.ID) {
		t.Fatalf("expected clicked notification %q removed", n1.ID)
	}

	// 10. Clicking a notification belonging to ANOTHER account (via parsed ID string) switches accounts and selects that peer!
	otherAcc := domain.AccountID("acc_personal")
	otherPeer := domain.PeerKey{Type: domain.PeerChat, ID: 3002}
	mgr.HandleNotificationClick("tgmsg:" + string(otherAcc) + "|" + otherPeer.String())
	waitUntil(t, disp, 3*time.Second, func() bool {
		return mgr.State.ActiveAccountID.Peek() == otherAcc && mgr.State.ActivePeer.Peek() == otherPeer
	}, "cross-account notification click switches account and opens target peer")

	// 11. Regaining window focus clears active peer's notification.
	mgr.SetWindowForeground(true)
	if !notifSpy.RemovedContains("tgmsg:" + string(otherAcc) + "|" + otherPeer.String()) {
		t.Fatalf("expected focusing window to clear active peer notification")
	}

	// 12. Badge toggle turns OS badge count to 0 and back on.
	mgr.SetNotificationBadge(false)
	disp.Drain()
	if badge, ok := notifSpy.LastBadgeCount(); !ok || badge != 0 {
		t.Fatalf("expected badge=0 after disabling NotificationBadge, got %d (ok=%v)", badge, ok)
	}
	mgr.SetNotificationBadge(true)
	disp.Drain()

	// 13. Disabling master notification switch clears all notifications and suppresses new messages.
	mgr.SetNotificationsEnabled(false)
	if notifSpy.ClearedCount() < 1 {
		t.Fatalf("expected ClearAll called when disabling NotificationsEnabled")
	}
	mgr.SetWindowForeground(false)
	mgr.SwitchAccount(activeAcc)
	waitUntil(t, disp, 3*time.Second, func() bool {
		return mgr.State.ActiveAccountID.Peek() == activeAcc
	}, "switch back to activeAcc")
	bMu.Lock()
	activeBackend = backends[activeAcc]
	bMu.Unlock()
	activeBackend.InjectNewMessage(domain.Message{
		ID:         70008,
		Peer:       dmPeer,
		SenderName: "Egoist",
		Outgoing:   false,
		Date:       time.Now(),
		Text:       "总开关关闭时不应通知",
		Status:     domain.StatusSent,
	})
	disp.Drain()
	time.Sleep(40 * time.Millisecond)
	if notifSpy.NotifiedCount() != 3 {
		t.Fatalf("expected master disable to suppress notifications, got count=%d", notifSpy.NotifiedCount())
	}

	// 14. Test notification feedback: success and ErrNotificationsDenied.
	mgr.SendTestNotification()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return strings.Contains(mgr.State.NotificationStatus.Peek(), "已发送测试通知")
	}, "test notification success status")

	notifSpy.mu.Lock()
	notifSpy.notifyErr = app.ErrNotificationsDenied
	notifSpy.mu.Unlock()
	mgr.SendTestNotification()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return strings.Contains(mgr.State.NotificationStatus.Peek(), "已拒绝")
	}, "test notification denied status")

	notifSpy.mu.Lock()
	notifSpy.notifyErr = errors.New("dbus unavailable")
	notifSpy.mu.Unlock()
	mgr.SendTestNotification()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return strings.Contains(mgr.State.NotificationStatus.Peek(), "dbus unavailable")
	}, "test notification error status")
}
