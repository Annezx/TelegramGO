package app_test

import (
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// queueDispatcher mirrors MyGo's ui.Context.Post: background goroutines enqueue
// callbacks and the single test (UI) goroutine drains them on each tick.
type queueDispatcher struct {
	ch chan func()
}

func newQueueDispatcher() *queueDispatcher {
	return &queueDispatcher{ch: make(chan func(), 256)}
}

func (d *queueDispatcher) Post(fn func()) {
	d.ch <- fn
}

func (d *queueDispatcher) Drain() {
	for {
		select {
		case fn := <-d.ch:
			fn()
		default:
			return
		}
	}
}

func waitUntil(t *testing.T, disp *queueDispatcher, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		disp.Drain()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	disp.Drain()
	if cond() {
		return
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

func TestActiveOnlyKeepAliveAndAccountSwitching(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(10*time.Millisecond), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 20 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()

	// Account 1 should connect; Account 2 stays sleeping.
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.AccountConnection("acc_work") == domain.ConnConnected &&
			len(mgr.State.Dialogs.Peek()) > 0
	}, "acc_work connected and dialogs synced")

	if got := mgr.AccountConnection("acc_personal"); got != domain.ConnSleeping {
		t.Fatalf("expected inactive acc_personal to be sleeping, got %s", got)
	}

	// Send a message in acc_work and verify optimistic -> confirmed transition.
	mgr.State.Draft.Set("测试多账号发送")
	mgr.SendDraft()
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return len(msgs) > 0 && msgs[len(msgs)-1].Text == "测试多账号发送" && msgs[len(msgs)-1].Status == domain.StatusSent
	}, "sent message confirmed")

	// Switch to Account 2: Account 2 connects, Account 1 enters sleeping after grace period.
	mgr.SwitchAccount("acc_personal")
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.AccountConnection("acc_personal") == domain.ConnConnected &&
			mgr.AccountConnection("acc_work") == domain.ConnSleeping
	}, "acc_personal connected and acc_work transitioned to sleeping")

	// Verify Account 2 shows its own isolated dialogs ("Sora").
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Title == "Sora" {
				return true
			}
		}
		return false
	}, "acc_personal dialogs loaded")

	// Logout Account 2 and verify automatic fallback to Account 1.
	mgr.LogoutAccount("acc_personal")
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ActiveAccountID.Peek() == "acc_work" &&
			mgr.AccountConnection("acc_work") == domain.ConnConnected &&
			len(mgr.State.Accounts.Peek()) == 1
	}, "fallback to acc_work after logout")
}

func TestAddAccountPhoneOTPAnd2FAFlow(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	mgr.OpenAddAccountModal()
	disp.Drain()
	mgr.State.AuthPhone.Set("+86 139 0000 1234")
	mgr.SubmitPhone()

	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.AuthStep.Peek() == domain.AuthStepCode &&
			mgr.State.AuthCodeLength.Peek() == 6
	}, "advance to AuthStepCode with 6-digit code")

	// Mock code "222222" triggers 2FA password step.
	mgr.SubmitAuthCode("222222")
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.AuthStep.Peek() == domain.AuthStepPassword
	}, "advance to AuthStepPassword")

	mgr.State.AuthPassword.Set("secret-2fa")
	mgr.SubmitAuthPassword()

	waitUntil(t, disp, 2*time.Second, func() bool {
		active := mgr.State.ActiveAccountID.Peek()
		return len(mgr.State.Accounts.Peek()) == 3 &&
			!mgr.State.ShowAddAccount.Peek() &&
			active != "acc_work" && active != "acc_personal" &&
			mgr.AccountConnection(active) == domain.ConnConnected &&
			len(mgr.State.Dialogs.Peek()) > 0
	}, "3rd account added, connected, and dialogs synced")
}
