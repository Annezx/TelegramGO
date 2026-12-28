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

type spyTrayWindow struct {
	minimized int
	maximized int
	closed    int
	hidden    int
	restored  int
	quit      int
}

func (s *spyTrayWindow) Minimize()        { s.minimized++ }
func (s *spyTrayWindow) ToggleMaximize()  { s.maximized++ }
func (s *spyTrayWindow) Close()           { s.closed++ }
func (s *spyTrayWindow) HideToTray()      { s.hidden++ }
func (s *spyTrayWindow) RestoreFromTray() { s.restored++ }
func (s *spyTrayWindow) QuitApp()         { s.quit++ }

func TestUICloseConfirmationDialogAndDefaultMinimizeToTraySetting(t *testing.T) {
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

	spy := &spyTrayWindow{}
	mgr.SetWindowController(spy)

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()
	tester.Frame()

	// 1. Clicking top-right close button opens the confirmation dialog (no quit/hide yet).
	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("click top-right close button: %v", err)
	}
	tester.Frame()
	if !mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected ShowCloseConfirm=true after clicking top-right close button")
	}
	if !tester.HasText("关闭 TelegramGO") {
		t.Fatalf("expected close confirmation title '关闭 TelegramGO'")
	}
	if spy.hidden != 0 || spy.quit != 0 {
		t.Fatalf("expected no hide/quit before confirmation, got %+v", spy)
	}

	// 2. Clicking "取消关闭" dismisses dialog with zero side effects.
	if err := tester.Click("取消关闭"); err != nil {
		t.Fatalf("click cancel close: %v", err)
	}
	tester.Frame()
	if mgr.State.ShowCloseConfirm.Peek() || spy.hidden != 0 || spy.quit != 0 {
		t.Fatalf("expected cancel to dismiss dialog cleanly: confirm=%v spy=%+v", mgr.State.ShowCloseConfirm.Peek(), spy)
	}

	// 3. Re-open confirmation -> click "确认最小化到托盘" without checkbox -> hides to tray, CloseToTray stays false.
	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("click close button again: %v", err)
	}
	tester.Frame()
	if err := tester.Click("确认最小化到托盘"); err != nil {
		t.Fatalf("click minimize to tray: %v", err)
	}
	tester.Frame()
	if mgr.State.ShowCloseConfirm.Peek() || spy.hidden != 1 || mgr.State.CloseToTray.Peek() {
		t.Fatalf("unexpected state after minimize-to-tray: confirm=%v hidden=%d closeToTray=%v",
			mgr.State.ShowCloseConfirm.Peek(), spy.hidden, mgr.State.CloseToTray.Peek())
	}

	// 4. Open Settings -> toggle "关闭按钮默认最小化到托盘" switch -> persists CloseToTray=true.
	mgr.State.ShowSettings.Set(true)
	tester.Frame()
	if _, ok := tester.Find("关闭按钮默认最小化到托盘"); !ok {
		t.Fatalf("expected '关闭按钮默认最小化到托盘' switch in Settings")
	}
	if err := tester.Click("关闭按钮默认最小化到托盘"); err != nil {
		t.Fatalf("click CloseToTray switch: %v", err)
	}
	tester.Frame()
	if !mgr.State.CloseToTray.Peek() {
		t.Fatalf("expected CloseToTray=true after toggling switch in Settings")
	}
	if !reg.Snapshot().CloseToTray {
		t.Fatalf("expected CloseToTray=true persisted immediately to registry")
	}
	if err := tester.Click("关闭设置"); err != nil {
		t.Fatalf("close Settings via X button: %v", err)
	}
	tester.Frame()

	// 5. With CloseToTray=true, clicking top-right close button skips confirmation dialog and hides directly to tray.
	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("click close button with CloseToTray=true: %v", err)
	}
	tester.Frame()
	if mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected no confirmation dialog when CloseToTray=true")
	}
	if spy.hidden != 2 {
		t.Fatalf("expected direct hide to tray (hidden=2), got %d", spy.hidden)
	}

	// 6. Turn CloseToTray back off in Settings -> confirmation dialog appears again -> verify "记住默认最小化到托盘" checkbox + dark mode + quit.
	mgr.State.ShowSettings.Set(true)
	mgr.State.ThemeMode.Set(domain.ThemeDark)
	tester.Frame()
	if err := tester.Click("关闭按钮默认最小化到托盘"); err != nil {
		t.Fatalf("turn off CloseToTray switch: %v", err)
	}
	tester.Frame()
	if mgr.State.CloseToTray.Peek() || reg.Snapshot().CloseToTray {
		t.Fatalf("expected CloseToTray=false persisted after toggling off")
	}
	if err := tester.Click("关闭设置"); err != nil {
		t.Fatalf("close Settings: %v", err)
	}
	tester.Frame()

	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("click close button after disabling CloseToTray: %v", err)
	}
	tester.Frame()
	if err := tester.Click("记住默认最小化到托盘"); err != nil {
		t.Fatalf("check remember minimize-to-tray checkbox: %v", err)
	}
	tester.Frame()
	if err := tester.Click("确认最小化到托盘"); err != nil {
		t.Fatalf("confirm minimize-to-tray with remember: %v", err)
	}
	tester.Frame()
	if !mgr.State.CloseToTray.Peek() || !reg.Snapshot().CloseToTray || spy.hidden != 3 {
		t.Fatalf("expected remember checkbox to enable & persist CloseToTray: signal=%v reg=%v hidden=%d",
			mgr.State.CloseToTray.Peek(), reg.Snapshot().CloseToTray, spy.hidden)
	}

	// Reset CloseToTray to test "确认退出程序" in Dark Mode.
	mgr.SetCloseToTray(false)
	tester.Frame()
	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("open close confirm for quit: %v", err)
	}
	tester.Frame()
	if err := tester.Click("确认退出程序"); err != nil {
		t.Fatalf("click confirm quit: %v", err)
	}
	tester.Frame()
	if spy.quit != 1 || mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected quit=1 and confirm closed, got quit=%d confirm=%v", spy.quit, mgr.State.ShowCloseConfirm.Peek())
	}

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
