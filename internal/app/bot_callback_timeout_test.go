package app_test

import (
	"context"
	"errors"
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

type callbackTimeoutTestBackend struct {
	backend.Backend

	mu         sync.Mutex
	targetPeer domain.PeerKey
	baseMsg    domain.Message
	serverMsg  domain.Message
	extraHist  []domain.Message

	callbackDelay time.Duration
	callbackErr   error
	callbackRes   *domain.BotCallbackResult
	getMsgErr     error
	onCallback    func()
}

func (b *callbackTimeoutTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
		b.mu.Lock()
		out := []domain.Message{b.serverMsg}
		out = append(out, b.extraHist...)
		b.mu.Unlock()
		return out, nil
	}
	return b.Backend.LoadHistory(ctx, peer, offsetID, limit)
}

func (b *callbackTimeoutTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *callbackTimeoutTestBackend) GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if peer == b.targetPeer && msgID == b.baseMsg.ID {
		if b.getMsgErr != nil {
			return nil, b.getMsgErr
		}
		cp := b.serverMsg
		return &cp, nil
	}
	return b.Backend.GetMessage(ctx, peer, msgID)
}

func (b *callbackTimeoutTestBackend) PressInlineCallback(ctx context.Context, peer domain.PeerKey, msgID int64, data []byte, isGame bool) (*domain.BotCallbackResult, error) {
	b.mu.Lock()
	delay := b.callbackDelay
	cbErr := b.callbackErr
	cbRes := b.callbackRes
	hook := b.onCallback
	b.mu.Unlock()

	if hook != nil {
		hook()
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, errors.New("rpcDoRequest: " + ctx.Err().Error())
		}
	}
	if cbErr != nil {
		return nil, cbErr
	}
	return cbRes, nil
}

func setupBotCallbackTimeoutManager(t *testing.T, cbTimeout time.Duration, mutate func(tb *callbackTimeoutTestBackend)) (*app.AccountManager, *queueDispatcher, *callbackTimeoutTestBackend, domain.Message) {
	t.Helper()
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	origMsg := domain.Message{
		ID:         7001,
		Peer:       peer,
		SenderName: "MenuBot",
		Text:       "第 1 页内容",
		Date:       time.Now().Add(-time.Minute),
		Status:     domain.StatusRead,
		ReplyMarkup: &domain.ReplyMarkup{
			Kind: domain.MarkupInline,
			Rows: []domain.KeyboardRow{
				{
					{
						Kind:         domain.BtnCallback,
						Text:         "下一页",
						CallbackData: []byte("page:2"),
					},
				},
			},
		},
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	var (
		mu sync.Mutex
		tb *callbackTimeoutTestBackend
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		inst := &callbackTimeoutTestBackend{
			Backend:    base,
			targetPeer: peer,
			baseMsg:    origMsg,
			serverMsg:  origMsg,
		}
		if mutate != nil {
			mutate(inst)
		}
		mu.Lock()
		tb = inst
		mu.Unlock()
		return inst, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:           reg,
		Factory:            factory,
		Dispatcher:         disp,
		DisconnectGrace:    10 * time.Millisecond,
		BotCallbackTimeout: cbTimeout,
		SeedAccounts:       mock.SeedAccounts(),
		MockMode:           true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	t.Cleanup(func() { mgr.Close() })

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected && !mgr.State.ActivePeer.Peek().IsZero()
	}, "connected")
	mgr.SelectPeer(peer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == origMsg.ID {
				return true
			}
		}
		return false
	}, "initial bot inline message loaded")

	mu.Lock()
	gotTB := tb
	mu.Unlock()
	return mgr, disp, gotTB, origMsg
}

func TestBotCallbackTimeoutSuppressedWhenBotEditsMessage(t *testing.T) {
	mgr, disp, tb, origMsg := setupBotCallbackTimeoutManager(t, 80*time.Millisecond, func(tb *callbackTimeoutTestBackend) {
		// Bot never calls answerCallbackQuery (so RPC hits context deadline exceeded),
		// but edits the message on the server to page 2.
		tb.callbackDelay = 500 * time.Millisecond
		tb.onCallback = func() {
			tb.mu.Lock()
			edited := tb.baseMsg
			edited.Text = "第 2 页内容"
			edited.EditDate = time.Now()
			edited.ReplyMarkup = &domain.ReplyMarkup{
				Kind: domain.MarkupInline,
				Rows: []domain.KeyboardRow{
					{{Kind: domain.BtnCallback, Text: "上一页", CallbackData: []byte("page:1")}},
				},
			}
			tb.serverMsg = edited
			tb.mu.Unlock()
		}
	})
	_ = tb

	mgr.PressInlineButton(origMsg, origMsg.ReplyMarkup.Rows[0][0], nil, nil)

	// Message should silently refresh to "第 2 页内容" with NO failure notice banner!
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == origMsg.ID && m.Text == "第 2 页内容" {
				return true
			}
		}
		return false
	}, "message updated from server after silent bot edit")

	time.Sleep(50 * time.Millisecond)
	disp.Drain()
	if notice := mgr.State.BotNotice.Peek(); notice != "" {
		t.Fatalf("expected silent success when bot edited message without answerCallbackQuery, got notice=%q", notice)
	}
}

func TestBotCallbackTimeoutSuppressedWhenBotSendsNewReply(t *testing.T) {
	mgr, disp, _, origMsg := setupBotCallbackTimeoutManager(t, 80*time.Millisecond, func(tb *callbackTimeoutTestBackend) {
		// Bot does not edit origMsg and does not call answerCallbackQuery,
		// instead sending a brand-new reply message.
		tb.callbackErr = errors.New("rpcDoRequest: context deadline exceeded")
		tb.onCallback = func() {
			tb.mu.Lock()
			tb.extraHist = []domain.Message{
				{
					ID:         7002,
					Peer:       tb.targetPeer,
					SenderName: "MenuBot",
					Text:       "这是机器人直接回复的新消息",
					Date:       time.Now(),
					Status:     domain.StatusRead,
				},
			}
			tb.mu.Unlock()
		}
	})

	mgr.PressInlineButton(origMsg, origMsg.ReplyMarkup.Rows[0][0], nil, nil)

	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 7002 && m.Text == "这是机器人直接回复的新消息" {
				return true
			}
		}
		return false
	}, "bot reply message synced after callback timeout")

	time.Sleep(50 * time.Millisecond)
	disp.Drain()
	if notice := mgr.State.BotNotice.Peek(); notice != "" {
		t.Fatalf("expected silent success when bot sent a new reply message, got notice=%q", notice)
	}
}

func TestBotCallbackTimeoutHumanizedErrorsNoRawDeadline(t *testing.T) {
	t.Run("HealthyLinkButUnresponsiveBot", func(t *testing.T) {
		mgr, disp, _, origMsg := setupBotCallbackTimeoutManager(t, 80*time.Millisecond, func(tb *callbackTimeoutTestBackend) {
			// Callback times out, GetMessage succeeds with unchanged message -> bot itself timed out.
			tb.callbackErr = errors.New("rpcDoRequest: context deadline exceeded")
		})
		mgr.PressInlineButton(origMsg, origMsg.ReplyMarkup.Rows[0][0], nil, nil)

		waitUntil(t, disp, 2*time.Second, func() bool {
			return mgr.State.BotNotice.Peek() != ""
		}, "bot timeout notice")
		got := mgr.State.BotNotice.Peek()
		if got != "机器人响应超时，请稍后重试" {
			t.Fatalf("expected friendly bot timeout notice, got %q", got)
		}
		if strings.Contains(got, "rpcDoRequest") || strings.Contains(got, "context deadline exceeded") {
			t.Fatalf("raw English RPC error leaked into notice: %q", got)
		}
	})

	t.Run("StalledNetworkLink", func(t *testing.T) {
		mgr, disp, _, origMsg := setupBotCallbackTimeoutManager(t, 80*time.Millisecond, func(tb *callbackTimeoutTestBackend) {
			// Both callback and GetMessage fail with deadline exceeded -> network/proxy timeout.
			tb.callbackErr = errors.New("rpcDoRequest: context deadline exceeded")
			tb.getMsgErr = context.DeadlineExceeded
		})
		mgr.PressInlineButton(origMsg, origMsg.ReplyMarkup.Rows[0][0], nil, nil)

		waitUntil(t, disp, 2*time.Second, func() bool {
			return mgr.State.BotNotice.Peek() != ""
		}, "network timeout notice")
		got := mgr.State.BotNotice.Peek()
		if got != "按钮回调超时，请检查网络连接或代理后重试" {
			t.Fatalf("expected friendly network timeout notice, got %q", got)
		}
	})

	t.Run("SlowBotSucceedsWithinTimeout", func(t *testing.T) {
		mgr, disp, _, origMsg := setupBotCallbackTimeoutManager(t, 500*time.Millisecond, func(tb *callbackTimeoutTestBackend) {
			tb.callbackDelay = 120 * time.Millisecond
			tb.callbackRes = &domain.BotCallbackResult{Message: "慢速机器人响应成功"}
		})
		mgr.PressInlineButton(origMsg, origMsg.ReplyMarkup.Rows[0][0], nil, nil)

		waitUntil(t, disp, 2*time.Second, func() bool {
			return mgr.State.BotNotice.Peek() == "慢速机器人响应成功"
		}, "slow bot toast received")
	})
}
