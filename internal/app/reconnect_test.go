package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type flakyReconnectBackend struct {
	backend.Backend
	accountID domain.AccountID

	mu              sync.Mutex
	connectCalls    int
	disconnectCalls int
	dropCh          chan error
	extraMsgs       map[domain.PeerKey][]domain.Message
	capturedEvents  []func(domain.Event)
}

func newFlakyReconnectBackend(base backend.Backend, accountID domain.AccountID) *flakyReconnectBackend {
	return &flakyReconnectBackend{
		Backend:   base,
		accountID: accountID,
		dropCh:    make(chan error, 8),
		extraMsgs: make(map[domain.PeerKey][]domain.Message),
	}
}

func (f *flakyReconnectBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	f.mu.Lock()
	f.connectCalls++
	f.capturedEvents = append(f.capturedEvents, onEvent)
	f.mu.Unlock()

	subCtx, subCancel := context.WithCancel(ctx)
	defer subCancel()

	done := make(chan error, 1)
	go func() {
		done <- f.Backend.Connect(subCtx, onEvent)
	}()

	select {
	case <-ctx.Done():
		subCancel()
		<-done
		return ctx.Err()
	case dropErr := <-f.dropCh:
		subCancel()
		<-done
		return dropErr
	case err := <-done:
		return err
	}
}

func (f *flakyReconnectBackend) Disconnect() error {
	f.mu.Lock()
	f.disconnectCalls++
	f.mu.Unlock()
	return f.Backend.Disconnect()
}

func (f *flakyReconnectBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	msgs, err := f.Backend.LoadHistory(ctx, peer, offsetID, limit)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	extras := append([]domain.Message(nil), f.extraMsgs[peer]...)
	f.mu.Unlock()
	if offsetID == 0 && len(extras) > 0 {
		msgs = append(msgs, extras...)
	}
	return msgs, nil
}

func (f *flakyReconnectBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	return f.LoadHistory(ctx, peer, 0, limit)
}

func (f *flakyReconnectBackend) SimulateDrop(err error) {
	f.dropCh <- err
}

func (f *flakyReconnectBackend) AddRemoteMessage(peer domain.PeerKey, msg domain.Message) {
	f.mu.Lock()
	f.extraMsgs[peer] = append(f.extraMsgs[peer], msg)
	f.mu.Unlock()
}

func (f *flakyReconnectBackend) ConnectCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connectCalls
}

func (f *flakyReconnectBackend) FirstEventCallback() func(domain.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.capturedEvents) == 0 {
		return nil
	}
	return f.capturedEvents[0]
}

func TestAutoReconnectAfterIdleDisconnectAndResync(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))

	var (
		mu       sync.Mutex
		backends = make(map[domain.AccountID]*flakyReconnectBackend)
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		fb := newFlakyReconnectBackend(base, cfg.Account.ID)
		mu.Lock()
		backends[cfg.Account.ID] = fb
		mu.Unlock()
		return fb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		ReconnectDelay:  20 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()

	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected && !mgr.State.ActivePeer.Peek().IsZero()
	}, "initial connection and peer selection")

	activeID := mgr.State.ActiveAccountID.Peek()
	activePeer := mgr.State.ActivePeer.Peek()

	mu.Lock()
	fb := backends[activeID]
	mu.Unlock()
	if fb == nil {
		t.Fatalf("expected active backend to be initialized")
	}

	// A new message arrives while the idle MTProto link drops.
	fb.AddRemoteMessage(activePeer, domain.Message{
		ID:         999001,
		Peer:       activePeer,
		SenderName: "Maya",
		Text:       "重连后自动补齐的离线消息",
		Date:       time.Now(),
		Status:     domain.StatusSent,
	})

	// Simulate an idle disconnect (EOF / socket death).
	fb.SimulateDrop(errors.New("EOF"))

	// Supervisor should automatically reconnect, clear banner, and re-sync the open chat!
	waitUntil(t, disp, 3*time.Second, func() bool {
		if fb.ConnectCount() < 2 {
			return false
		}
		if mgr.State.Connection.Peek() != domain.ConnConnected || mgr.State.StatusBanner.Peek() != "" {
			return false
		}
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 999001 && m.Text == "重连后自动补齐的离线消息" {
				return true
			}
		}
		return false
	}, "automatic reconnect and missed-message resync after idle EOF")
}

func TestPermanentAuthErrorStopsAutoReconnect(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))

	var (
		mu       sync.Mutex
		backends = make(map[domain.AccountID]*flakyReconnectBackend)
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		fb := newFlakyReconnectBackend(base, cfg.Account.ID)
		mu.Lock()
		backends[cfg.Account.ID] = fb
		mu.Unlock()
		return fb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		ReconnectDelay:  15 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected
	}, "initial connect")

	activeID := mgr.State.ActiveAccountID.Peek()
	mu.Lock()
	fb := backends[activeID]
	mu.Unlock()

	fb.SimulateDrop(errors.New("rpcDoRequest: rpc error code 401: AUTH_KEY_UNREGISTERED"))

	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnError &&
			strings.Contains(mgr.State.StatusBanner.Peek(), "登录会话已失效")
	}, "permanent auth error state")

	time.Sleep(80 * time.Millisecond)
	disp.Drain()
	if got := fb.ConnectCount(); got != 1 {
		t.Fatalf("expected permanent AUTH_KEY_UNREGISTERED to stop retry loop, got connectCalls=%d", got)
	}
}

func TestReconnectActiveAccountCancelsBackoffAndRebuildsBackend(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))

	var (
		mu           sync.Mutex
		factoryCalls atomic.Int32
		latest       *flakyReconnectBackend
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		factoryCalls.Add(1)
		fb := newFlakyReconnectBackend(base, cfg.Account.ID)
		mu.Lock()
		latest = fb
		mu.Unlock()
		return fb, nil
	}

	// Long 10s backoff so automatic retry would NOT finish within 2s unless ReconnectActiveAccount cancels it.
	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		ReconnectDelay:  10 * time.Second,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected
	}, "initial connect")

	mu.Lock()
	firstBackend := latest
	mu.Unlock()

	firstBackend.SimulateDrop(errors.New("i/o timeout"))
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnecting &&
			strings.Contains(mgr.State.StatusBanner.Peek(), "将在 10 秒后自动重连")
	}, "backoff status banner")

	// Manual one-click reconnect must immediately abort the 10s sleep and create a fresh backend instance.
	start := time.Now()
	mgr.ReconnectActiveAccount()

	waitUntil(t, disp, 2*time.Second, func() bool {
		return factoryCalls.Load() >= 2 &&
			mgr.State.Connection.Peek() == domain.ConnConnected &&
			mgr.State.StatusBanner.Peek() == ""
	}, "immediate recovery via ReconnectActiveAccount")

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("manual reconnect took too long (%v); should have canceled 10s backoff", elapsed)
	}
}

func TestStaleConnectionGenerationEventsIgnored(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))

	var (
		mu    sync.Mutex
		first *flakyReconnectBackend
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		fb := newFlakyReconnectBackend(base, cfg.Account.ID)
		mu.Lock()
		if first == nil {
			first = fb
		}
		mu.Unlock()
		return fb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		ReconnectDelay:  50 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected
	}, "initial connect")

	activeID := mgr.State.ActiveAccountID.Peek()
	mu.Lock()
	staleCb := first.FirstEventCallback()
	mu.Unlock()
	if staleCb == nil {
		t.Fatalf("expected captured event callback from generation 1")
	}

	// Trigger a brand-new connection generation.
	mgr.ReconnectActiveAccount()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected && mgr.State.StatusBanner.Peek() == ""
	}, "generation 2 connected")

	// Emit delayed stale disconnect/error events from superseded generation 1.
	staleCb(domain.Event{
		AccountID:  activeID,
		Kind:       domain.EventConnectionChanged,
		Connection: domain.ConnError,
		ErrorText:  "stale connection closed",
	})
	staleCb(domain.Event{
		AccountID:  activeID,
		Kind:       domain.EventConnectionChanged,
		Connection: domain.ConnSleeping,
	})

	disp.Drain()
	if got := mgr.State.Connection.Peek(); got != domain.ConnConnected {
		t.Fatalf("stale generation event corrupted live connection state: got %v, want ConnConnected", got)
	}
	if banner := mgr.State.StatusBanner.Peek(); banner != "" {
		t.Fatalf("stale generation event corrupted live StatusBanner: got %q, want empty", banner)
	}
}
