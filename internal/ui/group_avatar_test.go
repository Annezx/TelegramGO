package tgview_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

func TestGroupMemberAvatarsRenderedAndPrefetched(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	tester := ui.NewTester(tgview.RootView(mgr), 1120, 720)
	defer tester.Close()

	mgr.Start()

	// Wait until group messages & member avatar images finish prefetching and async decoding.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasKenjiImg := tester.Find("成员头像图片 Kenji")
		_, hasMayaImg := tester.Find("成员头像图片 Maya")
		if hasKenjiImg && hasMayaImg {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, ok := tester.Find("成员头像 Kenji"); !ok {
		t.Fatalf("expected group member avatar container for Kenji")
	}
	if _, ok := tester.Find("成员头像图片 Kenji"); !ok {
		t.Fatalf("expected prefetched group member avatar image for Kenji")
	}
	if _, ok := tester.Find("成员头像 Maya"); !ok {
		t.Fatalf("expected group member avatar container for Maya")
	}
	if _, ok := tester.Find("成员头像图片 Maya"); !ok {
		t.Fatalf("expected prefetched group member avatar image for Maya")
	}
	// Outgoing messages must not render a member avatar on the right side.
	if _, ok := tester.Find("成员头像 Alex Chen"); ok {
		t.Fatalf("did not expect member avatar for outgoing message sender Alex Chen")
	}

	// Switch to 1:1 DM ("Egoist"): incoming DM messages should not show group member avatars.
	if err := tester.Click("Egoist"); err != nil {
		t.Fatalf("click Egoist: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("MyGo 1.0 的 RichText") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("MyGo 1.0 的 RichText") {
		t.Fatalf("expected Egoist DM messages after switch")
	}
	if _, ok := tester.Find("成员头像 Egoist"); ok {
		t.Fatalf("did not expect group member avatar inside 1:1 DM")
	}

	// Switch to personal account's group where member "Taro" has no photo ID -> must show initials fallback avatar.
	mgr.SwitchAccount("acc_personal")
	personalGroup := domain.PeerKey{Type: domain.PeerChat, ID: 3002}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("周末咖啡探店小队") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mgr.SelectPeer(personalGroup)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("成员头像 Taro"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("成员头像 Taro"); !ok {
		t.Fatalf("expected initials fallback member avatar for Taro in personal group")
	}
	if !tester.HasExactText("T") {
		t.Fatalf("expected initials fallback text 'T' inside Taro's avatar")
	}
}

func TestRapidChatSwitchingUsesWarmCacheWithoutBlocking(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	tester := ui.NewTester(tgview.RootView(mgr), 1120, 720)
	defer tester.Close()

	mgr.Start()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("TelegramGO 核心开发组") && tester.HasText("Egoist") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	peers := []domain.PeerKey{
		{Type: domain.PeerChat, ID: 2001},
		{Type: domain.PeerUser, ID: 2002},
		{Type: domain.PeerChannel, ID: 2003},
	}

	// Warm each peer once.
	for _, p := range peers {
		mgr.SelectPeer(p)
		tester.Frame()
	}

	// Rapidly switch across warm peers and verify synchronous SelectPeer stays fast (non-blocking).
	start := time.Now()
	for round := 0; round < 10; round++ {
		for _, p := range peers {
			mgr.SelectPeer(p)
		}
	}
	elapsed := time.Since(start)
	tester.Frame()

	// 30 warm switches should finish well under 500ms even under -race instrumentation.
	if elapsed > 500*time.Millisecond {
		t.Fatalf("30 warm SelectPeer calls took %v (expected < 500ms)", elapsed)
	}
	if mgr.State.ActivePeer.Peek() != peers[len(peers)-1] {
		t.Fatalf("expected active peer %v, got %v", peers[len(peers)-1], mgr.State.ActivePeer.Peek())
	}
}
