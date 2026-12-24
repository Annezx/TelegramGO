package tgview_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

func TestRootViewMultiAccountRailAndMessaging(t *testing.T) {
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

	// Pump frames until async mock sync populates dialogs on the UI thread.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("TelegramGO 核心开发组") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !tester.HasText("TelegramGO 核心开发组") {
		t.Fatalf("expected initial work account dialog to be rendered")
	}

	// Click the second account ("Lin Personal") in the leftmost Rail bar.
	if err := tester.Click("Lin Personal"); err != nil {
		t.Fatalf("click second account in Rail bar: %v", err)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("Sora") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("Sora") {
		t.Fatalf("expected personal account dialog 'Sora' after switching via Rail bar")
	}

	// Verify opening the Add Account modal via the Rail "+" button.
	if err := tester.Click("添加账号"); err != nil {
		t.Fatalf("click add account button: %v", err)
	}
	tester.Frame()
	if !tester.HasText("添加新账号") {
		t.Fatalf("expected add account modal to open")
	}

	// Verify no reactive leaks or untracked signal reads in MyGo Native UI.
	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}
