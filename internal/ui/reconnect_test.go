package tgview_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

type uiFlakyBackend struct {
	backend.Backend
	dropCh chan error
}

func (b *uiFlakyBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	subCtx, subCancel := context.WithCancel(ctx)
	defer subCancel()

	done := make(chan error, 1)
	go func() {
		done <- b.Backend.Connect(subCtx, onEvent)
	}()

	select {
	case <-ctx.Done():
		subCancel()
		<-done
		return ctx.Err()
	case err := <-b.dropCh:
		subCancel()
		<-done
		return err
	case err := <-done:
		return err
	}
}

func TestUIDisconnectBannerAndManualReconnectButton(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))

	var (
		mu           sync.Mutex
		firstBackend *uiFlakyBackend
		factoryCalls int
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		fb := &uiFlakyBackend{
			Backend: base,
			dropCh:  make(chan error, 4),
		}
		mu.Lock()
		factoryCalls++
		if firstBackend == nil {
			firstBackend = fb
		}
		mu.Unlock()
		return fb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		DisconnectGrace: 10 * time.Millisecond,
		ReconnectDelay:  10 * time.Second,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()

	// Wait until initially connected and banner hidden.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.Connection.Peek() == domain.ConnConnected && mgr.State.StatusBanner.Peek() == "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if mgr.State.Connection.Peek() != domain.ConnConnected {
		t.Fatalf("expected initial ConnConnected, got %v", mgr.State.Connection.Peek())
	}
	if _, ok := tester.Find("立即重连 MTProto"); ok {
		t.Fatalf("reconnect button must be hidden while MTProto is healthy and online")
	}

	// Simulate an idle MTProto disconnect entering a 10s backoff window.
	mu.Lock()
	fb := firstBackend
	mu.Unlock()
	fb.dropCh <- errors.New("i/o timeout")

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasReconnectBtn := tester.Find("立即重连 MTProto")
		if hasReconnectBtn && strings.Contains(mgr.State.StatusBanner.Peek(), "MTProto 连接断开") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, ok := tester.Find("立即重连 MTProto"); !ok {
		t.Fatalf("expected one-click '立即重连 MTProto' button inside status banner on disconnect (banner=%q, conn=%v)",
			mgr.State.StatusBanner.Peek(), mgr.State.Connection.Peek())
	}

	// Click the one-click reconnect button -> immediately cancels 10s backoff and restores ConnConnected.
	if err := tester.Click("立即重连 MTProto"); err != nil {
		t.Fatalf("click 立即重连 MTProto: %v", err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		mu.Lock()
		calls := factoryCalls
		mu.Unlock()
		if calls >= 2 && mgr.State.Connection.Peek() == domain.ConnConnected && mgr.State.StatusBanner.Peek() == "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	if mgr.State.Connection.Peek() != domain.ConnConnected {
		t.Fatalf("expected ConnConnected after clicking manual reconnect, got %v (banner=%q)",
			mgr.State.Connection.Peek(), mgr.State.StatusBanner.Peek())
	}
	if _, ok := tester.Find("立即重连 MTProto"); ok {
		t.Fatalf("expected '立即重连 MTProto' button to disappear once reconnected")
	}

	// Verify both Light and Dark mode renders and zero leaked memos.
	if img := tester.Image(); img == nil || img.Bounds().Dx() <= 0 {
		t.Fatalf("expected non-empty Light mode render")
	}
	tester.SetDark(true)
	mgr.SetThemeMode(domain.ThemeDark)
	tester.Frame()
	if img := tester.Image(); img == nil || img.Bounds().Dx() <= 0 {
		t.Fatalf("expected non-empty Dark mode render")
	}
	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
