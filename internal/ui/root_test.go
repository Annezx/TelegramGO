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

type spyWindowController struct {
	minimized int
	maximized int
	closed    int
}

func (s *spyWindowController) Minimize()       { s.minimized++ }
func (s *spyWindowController) ToggleMaximize() { s.maximized++ }
func (s *spyWindowController) Close()          { s.closed++ }

func TestRootViewBottomAccountBarPopoverAndWindowControls(t *testing.T) {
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

	spyWin := &spyWindowController{}
	mgr.SetWindowController(spyWin)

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

	// Verify removed TG logo and theme toggle icon are no longer shown in the bar.
	if tester.HasExactText("TG") {
		t.Fatalf("expected TG badge icon to be removed")
	}
	if _, found := tester.AccessNamed("切换主题"); found {
		t.Fatalf("expected theme toggle button to be removed from main bar")
	}

	// Verify bottom account bar sits at the bottom of the dialog sidebar and matches composer bar height/Y.
	barRect, ok := tester.Find("账号切换栏")
	if !ok {
		t.Fatalf("expected bottom account bar '账号切换栏'")
	}
	composerRect, ok := tester.Find("消息输入栏")
	if !ok {
		t.Fatalf("expected chat composer bar '消息输入栏'")
	}
	if barRect.Y != composerRect.Y || barRect.H != composerRect.H {
		t.Fatalf("expected bottom bars to align exactly: left=%+v right=%+v", barRect, composerRect)
	}
	switchRect, ok := tester.Find("切换账号")
	if !ok {
		t.Fatalf("expected bottom account switcher trigger '切换账号'")
	}
	if switchRect.Y < 620 || switchRect.X > 320 {
		t.Fatalf("expected bottom account bar below dialog list, got %+v", switchRect)
	}

	// Verify embedded rounded-rectangle window controls in top-right of chat area.
	maxRect := tester.MaximizeButton()
	if maxRect.W <= 0 || maxRect.H <= 0 {
		t.Fatalf("expected MaximizeButton hit rect to be registered for Windows Snap Layouts, got %+v", maxRect)
	}
	if maxRect.X < 900 || maxRect.Y > 60 {
		t.Fatalf("expected MaximizeButton in top-right of chat area, got %+v", maxRect)
	}
	if !tester.DragRegionAt(ui.Point{X: 700, Y: 28}) {
		t.Fatalf("expected chat header area to be a draggable window handle")
	}

	if err := tester.Click("最小化窗口"); err != nil {
		t.Fatalf("click minimize button: %v", err)
	}
	if err := tester.Click("最大化窗口"); err != nil {
		t.Fatalf("click maximize button: %v", err)
	}
	if err := tester.Click("关闭窗口"); err != nil {
		t.Fatalf("click close button: %v", err)
	}
	if spyWin.minimized != 1 || spyWin.maximized != 1 || spyWin.closed != 1 {
		t.Fatalf("unexpected window control counts: %+v", spyWin)
	}

	// Open the upward account Popover from the bottom bar.
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("click bottom account switcher: %v", err)
	}
	tester.Frame()
	if !tester.HasText("账号列表") || !tester.HasText("2 个账号") {
		t.Fatalf("expected upward account popover showing '账号列表' and '2 个账号'")
	}

	// Click the second account ("Lin Personal") inside the Popover.
	if err := tester.Click("Lin Personal"); err != nil {
		t.Fatalf("click second account in popover: %v", err)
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
		t.Fatalf("expected personal account dialog 'Sora' after switching via popover")
	}

	// Re-open popover and click "添加账号" to open the Add Account modal.
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("re-open bottom account switcher: %v", err)
	}
	tester.Frame()
	if err := tester.Click("添加账号"); err != nil {
		t.Fatalf("click add account inside popover: %v", err)
	}
	tester.Frame()
	if !tester.HasText("添加新账号") {
		t.Fatalf("expected add account modal to open")
	}

	// Verify no reactive leaks or disposed memos in MyGo Native UI.
	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}
