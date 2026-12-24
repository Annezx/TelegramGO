package tgview_test

import (
	"os"
	"path/filepath"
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

	// Verify top-right action strip ordering: [Search SVG] [Info SVG] | [Minimize] [Maximize] [Close] with no pill box.
	searchBtnRect, ok := tester.Find("搜索聊天记录")
	if !ok {
		t.Fatalf("expected chat search SVG button '搜索聊天记录'")
	}
	infoBtnRect, ok := tester.Find("会话详情")
	if !ok {
		t.Fatalf("expected chat info SVG button '会话详情'")
	}
	minRect, ok := tester.Find("最小化窗口")
	if !ok {
		t.Fatalf("expected minimize button '最小化窗口'")
	}
	maxRect := tester.MaximizeButton()
	if maxRect.W <= 0 || maxRect.H <= 0 {
		t.Fatalf("expected MaximizeButton hit rect to be registered for Windows Snap Layouts, got %+v", maxRect)
	}
	closeRect, ok := tester.Find("关闭窗口")
	if !ok {
		t.Fatalf("expected close button '关闭窗口'")
	}
	if !(searchBtnRect.X < infoBtnRect.X && infoBtnRect.X < minRect.X && minRect.X < maxRect.X && maxRect.X < closeRect.X) {
		t.Fatalf("expected horizontal order Search < Info < Min < Max < Close, got search=%+v info=%+v min=%+v max=%+v close=%+v",
			searchBtnRect, infoBtnRect, minRect, maxRect, closeRect)
	}
	if maxRect.X < 900 || maxRect.Y > 60 {
		t.Fatalf("expected window controls in far top-right corner, got %+v", maxRect)
	}
	if !tester.DragRegionAt(ui.Point{X: 700, Y: 28}) {
		t.Fatalf("expected chat header area to be a draggable window handle")
	}

	// Verify clicking Search SVG toggles the in-chat search bar.
	if err := tester.Click("搜索聊天记录"); err != nil {
		t.Fatalf("click chat search button: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("当前会话搜索框"); !ok {
		t.Fatalf("expected in-chat search field after clicking Search SVG button")
	}
	if err := tester.Click("关闭消息搜索"); err != nil {
		t.Fatalf("click close chat search: %v", err)
	}
	tester.Frame()

	// Verify clicking Info SVG toggles the right-side info drawer.
	if err := tester.Click("会话详情"); err != nil {
		t.Fatalf("click chat info button: %v", err)
	}
	tester.Frame()
	if !tester.HasText("会话标识") {
		t.Fatalf("expected info drawer to open after clicking Info SVG button")
	}
	if err := tester.Click("关闭详情"); err != nil {
		t.Fatalf("click close info drawer: %v", err)
	}
	tester.Frame()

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

func TestMilestone3RichTextLightboxAndFileDrop(t *testing.T) {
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

	// Wait until the auto-prefetched photo preview button appears in the chat list.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("预览图片 telegramgo_preview.png"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("预览图片 telegramgo_preview.png"); !ok {
		t.Fatalf("expected auto-prefetched photo preview button '预览图片 telegramgo_preview.png'")
	}

	// Verify rich text code block and file card rendered.
	if !tester.HasText("TelegramGO_Milestone3_Architecture.md") {
		t.Fatalf("expected document card 'TelegramGO_Milestone3_Architecture.md'")
	}

	// Open Image Lightbox modal by clicking the photo preview.
	if err := tester.Click("预览图片 telegramgo_preview.png"); err != nil {
		t.Fatalf("click photo preview: %v", err)
	}
	tester.Frame()
	if !tester.HasText("图片预览") {
		t.Fatalf("expected lightbox modal with title '图片预览'")
	}
	if err := tester.Click("关闭图片预览"); err != nil {
		t.Fatalf("close lightbox modal: %v", err)
	}
	tester.Frame()
	if tester.HasText("图片预览") {
		t.Fatalf("expected lightbox modal to close")
	}

	// Drop a local file onto the chat pane and verify staged attachment bar appears and clears cleanly.
	tmpFile := filepath.Join(t.TempDir(), "release_notes.txt")
	if err := os.WriteFile(tmpFile, []byte("TelegramGO Milestone 3"), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	tester.DropFiles(ui.Point{X: 700, Y: 360}, tmpFile)
	tester.Frame()
	if !tester.HasText("release_notes.txt") || !tester.HasText("已添加待发送附件，可输入附带说明后点击发送") {
		t.Fatalf("expected staged attachment bar after dropping file onto chat pane")
	}

	if err := tester.Click("移除附件"); err != nil {
		t.Fatalf("click remove attachment: %v", err)
	}
	tester.Frame()
	if tester.HasText("已添加待发送附件，可输入附带说明后点击发送") {
		t.Fatalf("expected staged attachment bar to disappear after removing attachment")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestPillComposerAndEmojiPicker(t *testing.T) {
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

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("胶囊消息框"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify layout order: [Attach Circle] < [Pill Input ... Emoji] < [Mic Circle].
	attachRect, ok := tester.Find("添加附件")
	if !ok {
		t.Fatalf("expected circular attach button '添加附件'")
	}
	pillRect, ok := tester.Find("胶囊消息框")
	if !ok {
		t.Fatalf("expected capsule input box '胶囊消息框'")
	}
	emojiRect, ok := tester.Find("表情符号")
	if !ok {
		t.Fatalf("expected inline emoji button '表情符号'")
	}
	micRect, ok := tester.Find("语音消息")
	if !ok {
		t.Fatalf("expected circular microphone button '语音消息' when draft is empty")
	}
	if !(attachRect.X < pillRect.X && pillRect.X < emojiRect.X && emojiRect.X+emojiRect.W <= pillRect.X+pillRect.W && pillRect.X+pillRect.W < micRect.X) {
		t.Fatalf("unexpected pill composer geometry: attach=%+v pill=%+v emoji=%+v mic=%+v",
			attachRect, pillRect, emojiRect, micRect)
	}
	if attachRect.W != 42 || attachRect.H != 42 || micRect.W != 42 || micRect.H != 42 || pillRect.H != 42 {
		t.Fatalf("expected 42x42 circular buttons and 42px pill height: attach=%+v pill=%+v mic=%+v",
			attachRect, pillRect, micRect)
	}

	// Open Emoji Picker popover upward.
	if err := tester.Click("表情符号"); err != nil {
		t.Fatalf("click emoji button: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("搜索表情"); !ok {
		t.Fatalf("expected emoji picker search field '搜索表情'")
	}

	// Pick 🚀 from Recent tab and verify it inserts into draft and swaps mic -> send button.
	if err := tester.Click("表情 🚀"); err != nil {
		t.Fatalf("click rocket emoji: %v", err)
	}
	tester.Frame()
	if got := mgr.State.Draft.Peek(); got != "🚀" {
		t.Fatalf("expected draft to be '🚀', got %q", got)
	}
	if _, ok := tester.Find("发送消息"); !ok {
		t.Fatalf("expected right circular button to switch from mic to '发送消息'")
	}

	// Switch to Gestures tab and pick 👍.
	if err := tester.Click("表情分类 手势"); err != nil {
		t.Fatalf("click gestures tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("表情 👍"); err != nil {
		t.Fatalf("click thumbs-up emoji: %v", err)
	}
	tester.Frame()
	if got := mgr.State.Draft.Peek(); got != "🚀👍" {
		t.Fatalf("expected draft to be '🚀👍', got %q", got)
	}

	// Close emoji popover by toggling the smiley button, then click circular send button.
	if err := tester.Click("表情符号"); err != nil {
		t.Fatalf("close emoji popover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("发送消息"); err != nil {
		t.Fatalf("click circular send button: %v", err)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("语音消息"); ok && tester.HasText("🚀👍") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("🚀👍") {
		t.Fatalf("expected sent emoji message '🚀👍' in chat list")
	}
	if _, ok := tester.Find("语音消息"); !ok {
		t.Fatalf("expected right circular button to return to '语音消息' after sending")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}
