package app_test

import (
	"testing"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type spyTrayWindowController struct {
	minimized int
	maximized int
	closed    int
	hidden    int
	restored  int
	quit      int
}

var (
	_ app.WindowController     = (*spyTrayWindowController)(nil)
	_ app.TrayWindowController = (*spyTrayWindowController)(nil)
)

func (s *spyTrayWindowController) Minimize()        { s.minimized++ }
func (s *spyTrayWindowController) ToggleMaximize()  { s.maximized++ }
func (s *spyTrayWindowController) Close()           { s.closed++ }
func (s *spyTrayWindowController) HideToTray()      { s.hidden++ }
func (s *spyTrayWindowController) RestoreFromTray() { s.restored++ }
func (s *spyTrayWindowController) QuitApp()         { s.quit++ }

func TestCloseWindowConfirmTrayMinimizeAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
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

	spy := &spyTrayWindowController{}
	mgr.SetWindowController(spy)

	// Default: CloseToTray is false -> RequestCloseWindow opens confirmation dialog without hiding or quitting.
	if mgr.State.CloseToTray.Peek() {
		t.Fatalf("expected CloseToTray=false by default")
	}
	mgr.RequestCloseWindow()
	if !mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected ShowCloseConfirm=true when CloseToTray is false")
	}
	if spy.hidden != 0 || spy.quit != 0 {
		t.Fatalf("unexpected side effect before confirmation: %+v", spy)
	}

	// Cancel closes dialog only.
	mgr.CancelCloseConfirm()
	if mgr.State.ShowCloseConfirm.Peek() || spy.hidden != 0 || spy.quit != 0 {
		t.Fatalf("CancelCloseConfirm failed: confirm=%v spy=%+v", mgr.State.ShowCloseConfirm.Peek(), spy)
	}

	// Confirm minimize to tray without remember -> hides to tray, keeps CloseToTray=false.
	mgr.RequestCloseWindow()
	mgr.ConfirmMinimizeToTray(false)
	if mgr.State.ShowCloseConfirm.Peek() || mgr.State.CloseToTray.Peek() || spy.hidden != 1 {
		t.Fatalf("ConfirmMinimizeToTray(false) unexpected state: confirm=%v closeToTray=%v spy=%+v",
			mgr.State.ShowCloseConfirm.Peek(), mgr.State.CloseToTray.Peek(), spy)
	}

	// Restore from tray delegates cleanly.
	mgr.RestoreFromTray()
	if spy.restored != 1 {
		t.Fatalf("expected restored=1, got %d", spy.restored)
	}

	// Confirm minimize to tray WITH remember -> enables and persists CloseToTray=true.
	mgr.RequestCloseWindow()
	mgr.ConfirmMinimizeToTray(true)
	if !mgr.State.CloseToTray.Peek() || spy.hidden != 2 {
		t.Fatalf("ConfirmMinimizeToTray(true) failed: closeToTray=%v spy=%+v", mgr.State.CloseToTray.Peek(), spy)
	}

	// Subsequent RequestCloseWindow skips dialog and minimizes directly to tray.
	mgr.RequestCloseWindow()
	if mgr.State.ShowCloseConfirm.Peek() || spy.hidden != 3 {
		t.Fatalf("expected direct hide to tray when CloseToTray=true: confirm=%v spy=%+v",
			mgr.State.ShowCloseConfirm.Peek(), spy)
	}

	// Verify CloseToTray=true persisted across restart.
	reopened, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("reopen registry: %v", err)
	}
	if !reopened.Snapshot().CloseToTray {
		t.Fatalf("expected CloseToTray=true to persist in accounts.json")
	}

	// Disabling CloseToTray re-enables confirmation dialog and ConfirmQuitApp triggers full quit.
	mgr.SetCloseToTray(false)
	reopened2, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("reopen registry after disable: %v", err)
	}
	if reopened2.Snapshot().CloseToTray {
		t.Fatalf("expected CloseToTray=false persisted in accounts.json")
	}
	mgr.RequestCloseWindow()
	if !mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected confirmation dialog after disabling CloseToTray")
	}
	mgr.ConfirmQuitApp()
	if mgr.State.ShowCloseConfirm.Peek() || spy.quit != 1 {
		t.Fatalf("ConfirmQuitApp unexpected state: confirm=%v spy=%+v", mgr.State.ShowCloseConfirm.Peek(), spy)
	}
}
