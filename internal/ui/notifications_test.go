package tgview_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

type uiSpyNotificationService struct {
	mu          sync.Mutex
	notified    []app.SystemNotification
	cleared     int
	badgeCounts []int
}

func (s *uiSpyNotificationService) Supported() bool { return true }
func (s *uiSpyNotificationService) Notify(_ context.Context, n app.SystemNotification) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notified = append(s.notified, n)
	return nil
}
func (s *uiSpyNotificationService) Remove(string) {}
func (s *uiSpyNotificationService) ClearAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleared++
}
func (s *uiSpyNotificationService) SetBadgeCount(count int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.badgeCounts = append(s.badgeCounts, count)
}

func TestUISettingsNotificationsTabTogglesAndTestButton(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false)),
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	notifSpy := &uiSpyNotificationService{}
	mgr.SetNotificationService(notifSpy)

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()
	mgr.State.ShowSettings.Set(true)
	tester.Frame()

	// Switch to the "消息通知" Settings tab.
	if err := tester.Click("消息通知"); err != nil {
		t.Fatalf("click '消息通知' tab: %v", err)
	}
	tester.Frame()

	for _, label := range []string{
		"启用系统消息通知",
		"显示消息内容预览",
		"通知提示音",
		"显示未读角标",
		"发送测试通知",
	} {
		if _, ok := tester.Find(label); !ok {
			t.Fatalf("expected control %q in Notifications tab", label)
		}
	}

	// Toggle preview, sound, and badge switches -> verify immediate signal + disk persistence.
	if err := tester.Click("显示消息内容预览"); err != nil {
		t.Fatalf("toggle preview switch: %v", err)
	}
	if err := tester.Click("通知提示音"); err != nil {
		t.Fatalf("toggle sound switch: %v", err)
	}
	if err := tester.Click("显示未读角标"); err != nil {
		t.Fatalf("toggle badge switch: %v", err)
	}
	tester.Frame()

	snap := reg.Snapshot()
	if snap.NotificationPreview || snap.NotificationSound || snap.NotificationBadge {
		t.Fatalf("expected preview/sound/badge persisted false, got %+v", snap)
	}

	// Trigger test notification button -> verify spy receives it (silent since sound is off) and UI displays status.
	if err := tester.Click("发送测试通知"); err != nil {
		t.Fatalf("click '发送测试通知': %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if strings.Contains(mgr.State.NotificationStatus.Peek(), "已发送测试通知") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !strings.Contains(mgr.State.NotificationStatus.Peek(), "已发送测试通知") {
		t.Fatalf("expected test notification status text, got %q", mgr.State.NotificationStatus.Peek())
	}
	notifSpy.mu.Lock()
	if len(notifSpy.notified) != 1 || !notifSpy.notified[0].Silent {
		notifSpy.mu.Unlock()
		t.Fatalf("expected 1 silent test notification, got %+v", notifSpy.notified)
	}
	notifSpy.mu.Unlock()

	// Turn off master switch -> persists false and clears pending notifications.
	if err := tester.Click("启用系统消息通知"); err != nil {
		t.Fatalf("toggle master notifications switch: %v", err)
	}
	tester.Frame()
	if mgr.State.NotificationsEnabled.Peek() || reg.Snapshot().NotificationsEnabled {
		t.Fatalf("expected NotificationsEnabled=false persisted")
	}
	notifSpy.mu.Lock()
	cleared := notifSpy.cleared
	notifSpy.mu.Unlock()
	if cleared < 1 {
		t.Fatalf("expected ClearAll invoked when disabling master switch")
	}

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
