package tgview_test

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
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

	// Pump frames until async mock sync populates dialogs and transitions connection state to Connected on the UI thread.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("TelegramGO 核心开发组") && tester.HasText("活跃在线") {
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

	// Verify unified account switcher bar sits at the top of the dialog sidebar (58 DIP aligned with chat header)
	// with integrated live connection status, while the right composer bar maintains 62 DIP height.
	barRect, ok := tester.Find("账号切换栏")
	if !ok {
		t.Fatalf("expected top account bar '账号切换栏'")
	}
	composerRect, ok := tester.Find("消息输入栏")
	if !ok {
		t.Fatalf("expected chat composer bar '消息输入栏'")
	}
	if barRect.Y != 0 || barRect.H != 58 {
		t.Fatalf("expected top account switcher bar at Y=0 H=58, got %+v", barRect)
	}
	if composerRect.H != 62 {
		t.Fatalf("expected chat composer bar height 62, got %+v", composerRect)
	}
	if !tester.HasText("活跃在线") {
		t.Fatalf("expected integrated connection status '活跃在线' in top account switcher bar")
	}
	switchRect, ok := tester.Find("切换账号")
	if !ok {
		t.Fatalf("expected top account switcher trigger '切换账号'")
	}
	if switchRect.Y >= 58 || switchRect.X > 320 {
		t.Fatalf("expected top account switcher inside top-left bar, got %+v", switchRect)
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
	tester.Frame()
	if !mgr.State.ShowCloseConfirm.Peek() {
		t.Fatalf("expected close confirmation dialog after clicking '关闭窗口'")
	}
	if spyWin.closed != 0 {
		t.Fatalf("expected window not to close before confirmation, got closed=%d", spyWin.closed)
	}
	if err := tester.Click("确认退出程序"); err != nil {
		t.Fatalf("click confirm quit button: %v", err)
	}
	tester.Frame()
	if spyWin.minimized != 1 || spyWin.maximized != 1 || spyWin.closed != 1 {
		t.Fatalf("unexpected window control counts: %+v", spyWin)
	}

	// Bottom dock and upward account Popover must consistently show phone numbers (not @usernames) and real account avatars.
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("账号头像 Alex Chen"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("账号头像 Alex Chen"); !ok {
		t.Fatalf("expected bottom account switcher dock to render real avatar image '账号头像 Alex Chen'")
	}
	if !tester.HasText("+86 138 0013 8000") || tester.HasText("@alex_dev") {
		t.Fatalf("expected bottom account dock to display phone '+86 138 0013 8000' instead of '@alex_dev'")
	}

	// Open the upward account Popover from the bottom bar.
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("click bottom account switcher: %v", err)
	}
	tester.Frame()
	if !tester.HasText("账号列表") || !tester.HasText("2 个账号") {
		t.Fatalf("expected upward account popover showing '账号列表' and '2 个账号'")
	}
	if !tester.HasText("+86 138 0013 8000") || !tester.HasText("+1 415 555 0199") {
		t.Fatalf("expected account popover list to display phone numbers for all accounts")
	}
	if tester.HasText("@alex_dev") || tester.HasText("@lin_life") {
		t.Fatalf("expected account popover list NOT to display @usernames under names")
	}

	// Click the second account ("Lin Personal") inside the Popover.
	if err := tester.Click("Lin Personal"); err != nil {
		t.Fatalf("click second account in popover: %v", err)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasLinAvatar := tester.Find("账号头像 Lin Personal")
		if tester.HasText("Sora") && hasLinAvatar {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("Sora") {
		t.Fatalf("expected personal account dialog 'Sora' after switching via popover")
	}
	if _, ok := tester.Find("账号头像 Lin Personal"); !ok {
		t.Fatalf("expected bottom dock to render real avatar image '账号头像 Lin Personal' after switching")
	}

	// Re-open popover -> BOTH active (Lin Personal) AND sleeping (Alex Chen) accounts must render real cached avatars!
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("re-open bottom account switcher: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("账号头像 Alex Chen"); !ok {
		t.Fatalf("expected sleeping account 'Alex Chen' to keep rendering cached avatar in popover list")
	}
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

func TestMessageImageAndVideoPreviewLightbox(t *testing.T) {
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

	// Wait for both photo preview card and video preview card to render.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasPhoto := tester.Find("预览图片 telegramgo_preview.png")
		_, hasVideo := tester.Find("预览视频 telegramgo_gpu_demo.gif")
		if hasPhoto && hasVideo {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("预览图片 telegramgo_preview.png"); !ok {
		t.Fatalf("expected photo preview card in chat")
	}
	if _, ok := tester.Find("预览视频 telegramgo_gpu_demo.gif"); !ok {
		t.Fatalf("expected video preview card in chat")
	}

	// Open photo lightbox and verify zoom controls & gallery badge (1 / 2).
	if err := tester.Click("预览图片 telegramgo_preview.png"); err != nil {
		t.Fatalf("click photo preview card: %v", err)
	}
	tester.Frame()
	if !tester.HasText("图片预览") || !tester.HasText("1 / 2") {
		t.Fatalf("expected photo lightbox header with '图片预览' and '1 / 2'")
	}
	if err := tester.Click("放大图片"); err != nil {
		t.Fatalf("click zoom in: %v", err)
	}
	tester.Frame()
	if !tester.HasText("125%") {
		t.Fatalf("expected image zoom level to update to 125%%")
	}
	if err := tester.Click("重置图片缩放"); err != nil {
		t.Fatalf("click reset zoom: %v", err)
	}
	tester.Frame()
	if !tester.HasText("100%") {
		t.Fatalf("expected image zoom level to reset to 100%%")
	}

	// Navigate to next media item -> Video Preview lightbox with native ui.Video player.
	if err := tester.Click("下一项媒体"); err != nil {
		t.Fatalf("click next media in lightbox: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("视频播放器画面"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("视频预览") || !tester.HasText("2 / 2") {
		t.Fatalf("expected video lightbox header with '视频预览' and '2 / 2'")
	}
	if _, ok := tester.Find("视频播放器画面"); !ok {
		t.Fatalf("expected native ui.Video canvas '视频播放器画面'")
	}
	if _, ok := tester.Find("视频进度条"); !ok {
		t.Fatalf("expected video seek slider '视频进度条'")
	}

	// Exercise play/pause, mute, loop, and playback speed controls.
	if err := tester.Click("播放暂停视频"); err != nil {
		t.Fatalf("click video play/pause: %v", err)
	}
	if err := tester.Click("视频静音"); err != nil {
		t.Fatalf("click video mute: %v", err)
	}
	if err := tester.Click("循环播放"); err != nil {
		t.Fatalf("click video loop: %v", err)
	}
	if err := tester.Click("播放倍速"); err != nil {
		t.Fatalf("click video speed: %v", err)
	}
	tester.Frame()
	if !tester.HasText("1.5x") {
		t.Fatalf("expected playback rate to advance to 1.5x")
	}

	// Close video lightbox cleanly and reopen directly via the chat bubble video card.
	if err := tester.Click("关闭视频预览"); err != nil {
		t.Fatalf("close video lightbox: %v", err)
	}
	tester.Frame()
	if tester.HasExactText("视频预览") {
		t.Fatalf("expected video lightbox header to disappear")
	}
	if _, stillOpen := tester.Find("视频播放器画面"); stillOpen {
		t.Fatalf("expected video player canvas to unmount on close")
	}

	if err := tester.Click("预览视频 telegramgo_gpu_demo.gif"); err != nil {
		t.Fatalf("click video preview card directly: %v", err)
	}
	tester.Frame()
	if !tester.HasExactText("视频预览") {
		t.Fatalf("expected video lightbox to open directly from chat video card")
	}
	if _, ok := tester.Find("视频播放器画面"); !ok {
		t.Fatalf("expected video player canvas to mount when reopened")
	}
	if err := tester.Click("关闭视频预览"); err != nil {
		t.Fatalf("close video lightbox second time: %v", err)
	}
	tester.Frame()

	// Stage the cached photo file in composer and verify clickable thumbnail preview before sending.
	var cachedPhotoPath string
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == 104 && m.Media != nil {
			cachedPhotoPath = m.Media.LocalPath
			break
		}
	}
	if cachedPhotoPath == "" {
		t.Fatalf("expected cached photo path for staged attachment preview test")
	}
	mgr.AttachFile(cachedPhotoPath)
	tester.Frame()
	if !tester.HasText("已添加待发送图片，点击缩略图可先预览") {
		t.Fatalf("expected staged image preview caption in composer bar")
	}
	if err := tester.Click("预览待发送附件"); err != nil {
		t.Fatalf("click staged thumbnail preview: %v", err)
	}
	tester.Frame()
	if !tester.HasText("图片预览") {
		t.Fatalf("expected lightbox preview when clicking staged composer thumbnail")
	}
	if err := tester.Click("关闭图片预览"); err != nil {
		t.Fatalf("close staged preview lightbox: %v", err)
	}
	tester.Frame()
	if err := tester.Click("移除附件"); err != nil {
		t.Fatalf("remove staged attachment: %v", err)
	}
	tester.Frame()

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestDialogListAvatarsAndSelectedRowContrast(t *testing.T) {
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

	// Wait until dialog avatars finish prefetching and render as ui.Image elements.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasDevAvatar := tester.Find("会话头像 TelegramGO 核心开发组")
		_, hasEgoistAvatar := tester.Find("会话头像 Egoist")
		if hasDevAvatar && hasEgoistAvatar {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("会话头像 TelegramGO 核心开发组"); !ok {
		t.Fatalf("expected circular avatar image for 'TelegramGO 核心开发组'")
	}
	if _, ok := tester.Find("会话头像 Egoist"); !ok {
		t.Fatalf("expected circular avatar image for 'Egoist'")
	}
	// Saved Messages has no photo ID and should fall back to initials "SM".
	if !tester.HasExactText("SM") {
		t.Fatalf("expected initials fallback 'SM' for dialog without profile photo")
	}

	// Click 'Egoist' in the dialog list so the list has keyboard focus and selects the row.
	if err := tester.Click("Egoist"); err != nil {
		t.Fatalf("click dialog row 'Egoist': %v", err)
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
		t.Fatalf("expected Egoist conversation messages after clicking selected row")
	}

	// Verify rendered pixels of the focused selected row contain high-contrast dark title ink (not white-on-light-blue).
	frame := tester.Image()
	rowRect, ok := tester.Find("Egoist")
	if !ok {
		t.Fatalf("expected selected row rect for 'Egoist'")
	}
	darkTitlePixels := 0
	x0 := max(0, int(rowRect.X)+60)
	x1 := min(frame.Bounds().Max.X, int(rowRect.X+rowRect.W)-60)
	y0 := max(0, int(rowRect.Y)+8)
	y1 := min(frame.Bounds().Max.Y, int(rowRect.Y+rowRect.H/2))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := frame.RGBAAt(x, y)
			// Dark text ink has low luminance (< 110) against light blue selection (#DCEFFE).
			if int(c.R)+int(c.G)+int(c.B) < 330 {
				darkTitlePixels++
			}
		}
	}
	if darkTitlePixels < 20 {
		t.Fatalf("expected crisp dark title text pixels on light selected dialog row, found only %d", darkTitlePixels)
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestBotMenusKeyboardsAndTGShortLinksUI(t *testing.T) {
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

	// Wait until the demo bot dialog appears in the sidebar.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("TelegramGO 助手 Bot") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("TelegramGO 助手 Bot") {
		t.Fatalf("expected seeded bot dialog 'TelegramGO 助手 Bot' in sidebar")
	}

	// Open the demo bot conversation.
	if err := tester.Click("TelegramGO 助手 Bot"); err != nil {
		t.Fatalf("click demo bot dialog: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasMenu := tester.Find("机器人菜单")
		_, hasKB := tester.Find("机器人回复键盘")
		_, hasInline := tester.Find("内联按钮 📊 查询节点状态")
		if hasMenu && hasKB && hasInline {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("机器人菜单"); !ok {
		t.Fatalf("expected bot menu button '机器人菜单'")
	}
	if _, ok := tester.Find("机器人回复键盘"); !ok {
		t.Fatalf("expected bottom bot reply keyboard panel '机器人回复键盘'")
	}
	if _, ok := tester.Find("内联按钮 📊 查询节点状态"); !ok {
		t.Fatalf("expected inline keyboard button '内联按钮 📊 查询节点状态'")
	}

	// Verify top account bar stays anchored at Y=0 H=58 and right composer bar stays 62 DIP even with bot reply keyboard open.
	barRect, ok := tester.Find("账号切换栏")
	if !ok {
		t.Fatalf("expected top account bar")
	}
	composerRect, ok := tester.Find("消息输入栏")
	if !ok {
		t.Fatalf("expected composer bar")
	}
	if barRect.Y != 0 || barRect.H != 58 || composerRect.H != 62 {
		t.Fatalf("unexpected bar layout with bot reply keyboard open: topBar=%+v composer=%+v", barRect, composerRect)
	}

	// 1. Click inline callback button and verify callback notice arrives.
	if err := tester.Click("内联按钮 📊 查询节点状态"); err != nil {
		t.Fatalf("click inline status callback button: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if strings.Contains(mgr.State.BotNotice.Peek(), "DC5 在线") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(mgr.State.BotNotice.Peek(), "DC5 在线") {
		t.Fatalf("expected callback notice containing 'DC5 在线', got %q", mgr.State.BotNotice.Peek())
	}

	// 2. Collapse & re-expand bottom reply keyboard via composer pill keyboard toggle button.
	if err := tester.Click("切换回复键盘"); err != nil {
		t.Fatalf("click reply keyboard toggle to collapse: %v", err)
	}
	tester.Frame()
	if _, stillOpen := tester.Find("机器人回复键盘"); stillOpen {
		t.Fatalf("expected reply keyboard panel to collapse after clicking toggle")
	}
	if err := tester.Click("切换回复键盘"); err != nil {
		t.Fatalf("click reply keyboard toggle to re-expand: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("机器人回复键盘"); !ok {
		t.Fatalf("expected reply keyboard panel to re-expand after clicking toggle again")
	}

	// 3. Open upward bot command menu popover and execute /status.
	if err := tester.Click("机器人菜单"); err != nil {
		t.Fatalf("click bot menu button: %v", err)
	}
	tester.Frame()
	if !tester.HasText("机器人指令菜单") {
		t.Fatalf("expected upward bot command menu popover")
	}
	if _, ok := tester.Find("机器人网页应用 打开控制面板"); !ok {
		t.Fatalf("expected bot Mini App webview entry inside command popover")
	}
	if err := tester.Click("机器人命令 /status"); err != nil {
		t.Fatalf("click /status inside bot menu popover: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("活跃账号直连正常") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("活跃账号直连正常") {
		t.Fatalf("expected bot reply to /status command")
	}

	// 4. Test inline slash-command autocomplete bar (/li -> /links) and click auto-linkified t.me post link in message bubble.
	mgr.State.Draft.Set("/li")
	tester.Frame()
	if _, ok := tester.Find("补全命令 /links"); !ok {
		t.Fatalf("expected slash autocomplete item '补全命令 /links'")
	}
	if err := tester.Click("补全命令 /links"); err != nil {
		t.Fatalf("click slash autocomplete /links: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("打开短链 https://t.me/go_mtproto_news/302"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tester.Click("打开短链 https://t.me/go_mtproto_news/302"); err != nil {
		t.Fatalf("click in-message t.me short link: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.HighlightedMsgID.Peek() == 302 && tester.HasText("pure-Go SQLite FTS5 + gotd/td 离线缓存实战指南") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mgr.State.HighlightedMsgID.Peek() != 302 {
		t.Fatalf("expected highlighted message ID 302 after clicking t.me post link, got %d", mgr.State.HighlightedMsgID.Peek())
	}

	// 5. Enter tg://join?invite=TelegramGO_VIP in sidebar search box -> click quick-open banner -> join via invite modal.
	mgr.State.SearchQuery.Set("tg://join?invite=TelegramGO_VIP")
	tester.Frame()
	if _, ok := tester.Find("打开 Telegram 短链"); !ok {
		t.Fatalf("expected sidebar TG short-link quick-open button '打开 Telegram 短链'")
	}
	if err := tester.Click("打开 Telegram 短链"); err != nil {
		t.Fatalf("click sidebar TG short-link quick-open button: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("私密会话邀请") && tester.HasText("TelegramGO 内测交流群") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("TelegramGO 内测交流群") {
		t.Fatalf("expected invite preview modal displaying 'TelegramGO 内测交流群'")
	}
	if err := tester.Click("确认加入邀请会话"); err != nil {
		t.Fatalf("click confirm join invite button: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !tester.HasText("私密会话邀请") && tester.HasText("欢迎通过私密邀请短链加入本群！") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("欢迎通过私密邀请短链加入本群！") {
		t.Fatalf("expected joined private group welcome message after confirming invite")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestAppleLiquidGlassLightAndDarkRendering(t *testing.T) {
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
		_, hasAvatar := tester.Find("会话头像 TelegramGO 核心开发组")
		_, hasPhoto := tester.Find("预览图片 telegramgo_preview.png")
		_, hasVideo := tester.Find("预览视频 telegramgo_gpu_demo.gif")
		if hasAvatar && hasPhoto && hasVideo {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	snapDir := os.Getenv("TELEGRAMGO_SNAPSHOT_DIR")
	saveSnap := func(name string, img image.Image) {
		if snapDir == "" {
			return
		}
		_ = os.MkdirAll(snapDir, 0o755)
		f, err := os.Create(filepath.Join(snapDir, name))
		if err != nil {
			t.Fatalf("create snapshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode snapshot %s: %v", name, err)
		}
	}

	// Render Light Mode main view (with real avatars, photo/video bubbles, frosted sidebar & Liquid Glass composer).
	tester.Frame()
	lightImg := tester.Image()
	saveSnap("light_main.png", lightImg)

	// Switch to Bot view and open Bot Menu Popover in Light Mode.
	if err := tester.Click("TelegramGO 助手 Bot"); err != nil {
		t.Fatalf("click bot dialog: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("机器人菜单"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tester.Click("机器人菜单"); err != nil {
		t.Fatalf("open bot menu popover: %v", err)
	}
	tester.Frame()
	saveSnap("light_bot_menu.png", tester.Image())

	// Close bot menu, pump a frame so the popover unmounts cleanly, then inspect Dark Mode glass rendering.
	if err := tester.Click("机器人菜单"); err != nil {
		t.Fatalf("close bot menu popover: %v", err)
	}
	tester.Frame()

	tester.SetDark(true)
	tester.Frame()
	saveSnap("dark_bot.png", tester.Image())

	if err := tester.Click("TelegramGO 核心开发组"); err != nil {
		t.Fatalf("switch back to main group: %v", err)
	}
	tester.Frame()
	if err := tester.Click("会话详情"); err != nil {
		t.Fatalf("open frosted info drawer in dark mode: %v", err)
	}
	tester.Frame()
	darkImg := tester.Image()
	saveSnap("dark_main_info.png", darkImg)

	// Verify Dark Mode actually changes rendered chat canvas luminance cleanly compared to Light Mode.
	lightC := lightImg.RGBAAt(720, 120)
	darkC := darkImg.RGBAAt(720, 120)
	lightLuma := int(lightC.R) + int(lightC.G) + int(lightC.B)
	darkLuma := int(darkC.R) + int(darkC.G) + int(darkC.B)
	if lightLuma <= darkLuma+200 {
		t.Fatalf("expected clear luminance shift between light (%+v) and dark (%+v) glass themes", lightC, darkC)
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestVoiceMessageUIAndAccountPopoverGlass(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	tone := audiocapture.NewToneBackend(440, 0.35, audiocapture.Format{SampleRate: 24000, Channels: 1}, 0, true)

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		AudioBackend:    tone,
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

	snapDir := os.Getenv("TELEGRAMGO_SNAPSHOT_DIR")
	saveSnap := func(name string, img image.Image) {
		if snapDir == "" {
			return
		}
		_ = os.MkdirAll(snapDir, 0o755)
		f, err := os.Create(filepath.Join(snapDir, name))
		if err != nil {
			t.Fatalf("create snapshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode snapshot %s: %v", name, err)
		}
	}

	// 1. Open Account Switcher popover (matching Bot Menu Liquid Glass) & capture light snapshot.
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("open account switcher popover: %v", err)
	}
	tester.Frame()
	if !tester.HasText("账号列表") || !tester.HasText("Lin Personal") {
		t.Fatalf("expected account popover entries to render")
	}
	saveSnap("light_account_popover.png", tester.Image())

	// Close account switcher popover before interacting with dialogs.
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("close account switcher popover: %v", err)
	}
	tester.Frame()

	// 2. Open Egoist dialog and interact with the seeded voice message bubble.
	if err := tester.Click("Egoist"); err != nil {
		t.Fatalf("click Egoist dialog: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasPlay := tester.Find("播放语音 voice_egoist.ogg")
		_, hasWave := tester.Find("语音波形 voice_egoist.ogg")
		if hasPlay && hasWave {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := tester.Find("播放语音 voice_egoist.ogg"); !ok {
		t.Fatalf("expected voice message play button '播放语音 voice_egoist.ogg'")
	}

	// Click Play -> auto-download & start playback -> speed pill appears.
	if err := tester.Click("播放语音 voice_egoist.ogg"); err != nil {
		t.Fatalf("click voice play button: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.PlayingVoiceActive.Peek() {
			if _, ok := tester.Find("语音倍速"); ok {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !mgr.State.PlayingVoiceActive.Peek() {
		t.Fatalf("expected voice playback to become active after clicking play")
	}

	// Click speed toggle pill -> 1.5x.
	if err := tester.Click("语音倍速"); err != nil {
		t.Fatalf("click voice speed pill: %v", err)
	}
	tester.Frame()
	if !tester.HasText("1.5x") {
		t.Fatalf("expected speed pill to update to 1.5x")
	}

	// Click center of waveform -> seeks to ~50%.
	if err := tester.Click("语音波形 voice_egoist.ogg"); err != nil {
		t.Fatalf("click voice waveform to seek: %v", err)
	}
	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.PlayingVoicePos.Peek() >= 1.0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if pos := mgr.State.PlayingVoicePos.Peek(); pos < 1.0 {
		t.Fatalf("expected waveform click seek to advance position >= 1.0s, got %.2fs", pos)
	}
	saveSnap("light_voice_bubble.png", tester.Image())

	// 3. Click right circular Microphone button to enter live Liquid Glass recording bar.
	if err := tester.Click("语音消息"); err != nil {
		t.Fatalf("click microphone button: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasCapsule := tester.Find("语音录制胶囊")
		_, hasCancel := tester.Find("取消录音")
		_, hasSend := tester.Find("发送语音")
		if hasCapsule && hasCancel && hasSend && mgr.State.RecordingDuration.Peek() >= 0.30 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !mgr.State.RecordingVoice.Peek() {
		t.Fatalf("expected RecordingVoice to be true after clicking mic")
	}

	// Top account bar and right composer bar dimensions must remain invariant during live recording.
	barRect, ok := tester.Find("账号切换栏")
	if !ok {
		t.Fatalf("expected '账号切换栏' during recording")
	}
	composerRect, ok := tester.Find("消息输入栏")
	if !ok {
		t.Fatalf("expected '消息输入栏' during recording")
	}
	if barRect.Y != 0 || barRect.H != 58 || composerRect.H != 62 {
		t.Fatalf("unexpected bar layout during recording: topBar=%+v composer=%+v", barRect, composerRect)
	}
	saveSnap("light_voice_recording.png", tester.Image())

	// 4. Click Send Voice -> encodes Ogg Opus and appends outgoing voice message bubble.
	if err := tester.Click("发送语音"); err != nil {
		t.Fatalf("click send voice button: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	var sentFound bool
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.RecordingVoice.Peek() {
			for _, m := range mgr.State.Messages.Peek() {
				if m.Outgoing && m.Status == domain.StatusSent && m.Media != nil && m.Media.Kind == domain.MediaVoice {
					sentFound = true
					break
				}
			}
			if sentFound {
				if _, ok := tester.Find("消息输入框"); ok {
					break
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !sentFound {
		t.Fatalf("expected recorded outgoing voice message to appear as StatusSent")
	}
	tester.Frame()
	saveSnap("light_voice_sent.png", tester.Image())

	// 5. Switch to Dark Mode and open Account Popover over voice conversation to visually verify both.
	tester.SetDark(true)
	tester.Frame()
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("open dark mode account switcher popover: %v", err)
	}
	tester.Frame()
	saveSnap("dark_voice_and_account_popover.png", tester.Image())

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

type holdQRBackend struct {
	backend.Backend
}

func (h *holdQRBackend) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (bool, string, *domain.AccountProfile, error) {
	if onToken != nil {
		onToken("tg://login?token=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA", time.Now().Add(30*time.Second))
	}
	<-ctx.Done()
	return false, "", nil, ctx.Err()
}

func TestQRLoginRendersVisualQRCodeNotRawLink(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		b, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &holdQRBackend{Backend: b}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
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
		if tester.HasText("TelegramGO 核心开发组") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Open Add Account modal and switch to QR login.
	mgr.OpenAddAccountModal()
	tester.Frame()
	if err := tester.Click("扫码登录 (QR)"); err != nil {
		t.Fatalf("click QR login button: %v", err)
	}

	var qrRect ui.Rect
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if r, ok := tester.Find("登录二维码"); ok && r.W >= 180 && r.H >= 180 {
			qrRect = r
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if qrRect.W < 180 || qrRect.H < 180 {
		t.Fatalf("expected rendered QR code box >= 180x180, got %+v", qrRect)
	}

	// Regression check: raw tg://login link must NOT be shown as visible text in place of the QR code.
	if tester.HasText("tg://login") {
		t.Fatalf("expected visual QR code rather than raw tg://login URL text")
	}

	// Verify rendered pixels inside the QR bounds contain dark QR modules, pure white quiet zone, and Telegram blue emblem.
	img := tester.Image()
	var darkPixels, lightPixels, blueEmblemPixels int
	for y := int(qrRect.Y); y < int(qrRect.Y+qrRect.H); y++ {
		for x := int(qrRect.X); x < int(qrRect.X+qrRect.W); x++ {
			c := img.RGBAAt(x, y)
			if c.R < 35 && c.G < 45 && c.B < 65 {
				darkPixels++
			} else if c.R > 240 && c.G > 240 && c.B > 240 {
				lightPixels++
			} else if c.B > 200 && c.G > 140 && c.R < 80 {
				blueEmblemPixels++
			}
		}
	}
	if darkPixels < 2500 || lightPixels < 4000 || blueEmblemPixels < 200 {
		t.Fatalf("expected rich QR code modules + quiet zone + blue center emblem, got dark=%d light=%d blue=%d",
			darkPixels, lightPixels, blueEmblemPixels)
	}

	snapDir := os.Getenv("TELEGRAMGO_SNAPSHOT_DIR")
	saveSnap := func(name string, snap image.Image) {
		if snapDir == "" {
			return
		}
		_ = os.MkdirAll(snapDir, 0o755)
		f, err := os.Create(filepath.Join(snapDir, name))
		if err != nil {
			t.Fatalf("create snapshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, snap); err != nil {
			t.Fatalf("encode snapshot %s: %v", name, err)
		}
	}
	saveSnap("light_qr_login.png", img)

	// Capture Dark Mode QR card render too to verify crisp white card contrast.
	tester.SetDark(true)
	tester.Frame()
	saveSnap("dark_qr_login.png", tester.Image())

	// Switch back to phone login cleanly (must cancel in-flight QR goroutine).
	if err := tester.Click("改用手机号登录"); err != nil {
		t.Fatalf("click switch back to phone login: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("手机号"); !ok {
		t.Fatalf("expected phone input after switching back from QR login")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

type pagedHistoryBackend struct {
	backend.Backend
	dlg  domain.Dialog
	msgs []domain.Message
}

func (p *pagedHistoryBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	return p.Backend.Connect(ctx, func(ev domain.Event) {
		if ev.Kind == domain.EventDialogsSynced {
			ev.Dialogs = append([]domain.Dialog{p.dlg}, ev.Dialogs...)
		}
		if onEvent != nil {
			onEvent(ev)
		}
	})
}

func (p *pagedHistoryBackend) LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error) {
	base, err := p.Backend.LoadDialogs(ctx, limit)
	if err != nil {
		return nil, err
	}
	return append([]domain.Dialog{p.dlg}, base...), nil
}

func (p *pagedHistoryBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	return p.LoadHistoryWithOffset(ctx, peer, offsetID, 0, limit)
}

func (p *pagedHistoryBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer != p.dlg.Peer {
		return p.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
	}
	if limit <= 0 {
		limit = 40
	}
	desc := make([]domain.Message, len(p.msgs))
	for i := range p.msgs {
		desc[i] = p.msgs[len(p.msgs)-1-i]
	}
	start := 0
	if offsetID > 0 {
		start = len(desc)
		for i, m := range desc {
			if m.ID < offsetID {
				start = i
				break
			}
		}
	}
	start += addOffset
	if start < 0 {
		start = 0
	}
	if start >= len(desc) {
		return nil, nil
	}
	end := min(start+limit, len(desc))
	chunk := desc[start:end]
	out := make([]domain.Message, len(chunk))
	for i := range chunk {
		out[i] = chunk[len(chunk)-1-i]
	}
	return out, nil
}

func TestUnreadJumpScrollUpHistoryPaginationAndJumpButtonUI(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	peer := domain.PeerKey{Type: domain.PeerChannel, ID: 9002}
	now := time.Now()
	const total = 90
	const readMax = 45
	msgs := make([]domain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, domain.Message{
			ID:         int64(i),
			Peer:       peer,
			SenderName: "DevBot",
			Outgoing:   false,
			Date:       now.Add(-time.Duration(total-i) * time.Minute),
			Text:       "历史消息 #" + strconvItoa(i) + " — 测试未读定位与上拉翻页",
			Status:     domain.StatusSent,
		})
	}
	dlg := domain.Dialog{
		Peer:            peer,
		Title:           "长历史测试群",
		AvatarColor:     "#007AFF",
		MemberCount:     128,
		LastMessageID:   total,
		LastMessageText: msgs[len(msgs)-1].Text,
		LastMessageAt:   msgs[len(msgs)-1].Date,
		UnreadCount:     total - readMax,
		ReadInboxMaxID:  readMax,
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		b, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &pagedHistoryBackend{Backend: b, dlg: dlg, msgs: msgs}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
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

	// Wait for sidebar dialog list and switch to "长历史测试群" (45 unread messages starting at #46).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("长历史测试群") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tester.Click("长历史测试群"); err != nil {
		t.Fatalf("click long history dialog: %v", err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasDivider := tester.Find("未读消息分隔条")
		_, hasJump := tester.Find("跳到最新消息")
		if hasDivider && hasJump && tester.HasText("历史消息 #46") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	if _, ok := tester.Find("未读消息分隔条"); !ok {
		t.Fatalf("expected '未读消息分隔条' to be positioned in viewport")
	}
	if !tester.HasText("历史消息 #46") {
		t.Fatalf("expected first unread message '历史消息 #46' in viewport")
	}
	if tester.HasText("历史消息 #89") || !mgr.State.HasNewerHistory.Peek() {
		t.Fatalf("expected chat NOT to skip straight to latest messages (#89/#90) when 45 unread exist")
	}
	if _, ok := tester.Find("跳到最新消息"); !ok {
		t.Fatalf("expected floating '跳到最新消息' button when scrolled away from latest")
	}

	snapDir := os.Getenv("TELEGRAMGO_SNAPSHOT_DIR")
	saveSnap := func(name string, snap image.Image) {
		if snapDir == "" {
			return
		}
		_ = os.MkdirAll(snapDir, 0o755)
		f, err := os.Create(filepath.Join(snapDir, name))
		if err != nil {
			t.Fatalf("create snapshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, snap); err != nil {
			t.Fatalf("encode snapshot %s: %v", name, err)
		}
	}
	saveSnap("light_unread_jump.png", tester.Image())

	// Scroll UP to the top of the message list -> must automatically fetch older historical messages (< initial oldest)!
	initialOldest := mgr.State.Messages.Peek()[0].ID
	listRect, ok := tester.Find("消息记录")
	if !ok {
		t.Fatalf("expected message list '消息记录'")
	}
	center := ui.Point{X: listRect.X + listRect.W/2, Y: listRect.Y + listRect.H/2}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Scroll(center, 0, -500)
		tester.Frame()
		cur := mgr.State.Messages.Peek()
		if len(cur) > 0 && cur[0].ID < initialOldest && !mgr.State.LoadingOlderHistory.Peek() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if curOldest := mgr.State.Messages.Peek()[0].ID; curOldest >= initialOldest {
		t.Fatalf("expected scrolling up to load older messages (< %d), still at %d", initialOldest, curOldest)
	}

	// Capture Dark Mode render showing scrolled-up older history & floating jump button cleanly.
	tester.SetDark(true)
	tester.Frame()
	saveSnap("dark_unread_jump.png", tester.Image())

	// Click floating "跳到最新消息" -> jumps to message #90 and clears remaining unread count.
	if err := tester.Click("跳到最新消息"); err != nil {
		t.Fatalf("click jump-to-latest button: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.HasNewerHistory.Peek() && tester.HasText("历史消息 #89") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tester.HasText("历史消息 #89") {
		t.Fatalf("expected clicking '跳到最新消息' to reveal latest messages (#89/#90)")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func TestSidebarSearchPillFolderTabsArchiveAndContextMenuUI(t *testing.T) {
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
		if tester.HasText("TelegramGO 核心开发组") && tester.HasText("所有聊天") && tester.HasText("已归档聊天") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Verify macOS pill search bar + flat underline folder tabs ("所有聊天", "未读", "机器人") + "已归档聊天" entry row.
	if _, ok := tester.Find("会话搜索栏"); !ok {
		t.Fatalf("expected rounded pill search container '会话搜索栏'")
	}
	if !tester.HasText("搜索 (Ctrl+K)") && !tester.HasText("搜索 (⌘K)") {
		t.Fatalf("expected centered shortcut search placeholder '搜索 (Ctrl+K)' or '搜索 (⌘K)'")
	}
	if _, ok := tester.Find("分组 所有聊天"); !ok {
		t.Fatalf("expected folder tab '分组 所有聊天'")
	}
	if _, ok := tester.Find("分组 未读"); !ok {
		t.Fatalf("expected folder tab '分组 未读'")
	}
	if _, ok := tester.Find("分组 机器人"); !ok {
		t.Fatalf("expected folder tab '分组 机器人'")
	}
	if _, ok := tester.Find("已归档聊天入口"); !ok {
		t.Fatalf("expected '已归档聊天入口' row at top of 所有聊天")
	}

	snapDir := os.Getenv("TELEGRAMGO_SNAPSHOT_DIR")
	saveSnap := func(name string, snap image.Image) {
		if snapDir == "" {
			return
		}
		_ = os.MkdirAll(snapDir, 0o755)
		f, err := os.Create(filepath.Join(snapDir, name))
		if err != nil {
			t.Fatalf("create snapshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, snap); err != nil {
			t.Fatalf("encode snapshot %s: %v", name, err)
		}
	}
	saveSnap("light_sidebar_tabs.png", tester.Image())

	// 2. Test folder tab switching ("机器人" shows bot dialog only; "未读" shows unread dialogs; back to "所有聊天").
	if err := tester.Click("分组 机器人"); err != nil {
		t.Fatalf("click bot folder tab: %v", err)
	}
	tester.Frame()
	if !tester.HasText("TelegramGO 助手 Bot") || tester.HasText("Saved Messages") {
		t.Fatalf("expected '机器人' tab to filter only bot dialogs")
	}

	if err := tester.Click("分组 未读"); err != nil {
		t.Fatalf("click unread folder tab: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Egoist") || tester.HasText("Saved Messages") {
		t.Fatalf("expected '未读' tab to show unread dialogs and hide read Saved Messages")
	}

	if err := tester.Click("分组 所有聊天"); err != nil {
		t.Fatalf("click all chats folder tab: %v", err)
	}
	tester.Frame()

	// 3. Test Cmd/Ctrl+K shortcut focuses pill search input and searches across both main & archived chats.
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Type("存档")
	tester.Frame()
	if !tester.HasText("开源社区存档通知") || !tester.HasText("已归档") {
		t.Fatalf("expected Cmd/Ctrl+K search to find archived dialog '开源社区存档通知' with '已归档' badge")
	}
	if err := tester.Click("清除搜索"); err != nil {
		t.Fatalf("click clear search button: %v", err)
	}
	tester.Frame()
	if mgr.State.SearchQuery.Peek() != "" {
		t.Fatalf("expected search query cleared")
	}

	// 4. Right-click dialog row "Egoist" -> verify full macOS PopoverMenu opens cleanly.
	egoistRect, ok := tester.Find("Egoist")
	if !ok {
		t.Fatalf("expected dialog row 'Egoist'")
	}
	tester.RightClickAt(egoistRect.Center())
	tester.Frame()
	for _, want := range []string{"置顶会话", "标记为已读", "关闭通知", "归档会话", "查看会话详情", "清空聊天记录", "删除会话"} {
		if !tester.HasText(want) {
			t.Fatalf("expected right-click context menu to show %q", want)
		}
	}
	saveSnap("light_sidebar_menu.png", tester.Image())

	// Capture Dark Mode render with open right-click context menu and new sidebar header.
	tester.SetDark(true)
	tester.Frame()
	saveSnap("dark_sidebar_menu.png", tester.Image())
	tester.SetDark(false)
	tester.Frame()

	// 5. Choose "归档会话" from the open context menu -> Egoist moves out of main list into Archived Chats.
	if err := tester.Click("归档会话"); err != nil {
		t.Fatalf("click '归档会话' in context menu: %v", err)
	}
	tester.Frame()
	if _, stillInMain := tester.Find("Egoist"); stillInMain {
		t.Fatalf("expected Egoist to leave main '所有聊天' list after archiving")
	}

	// 6. Click "已归档聊天入口" -> verify dedicated archive view shows Egoist and seeded archived channel.
	if err := tester.Click("已归档聊天入口"); err != nil {
		t.Fatalf("click archived chats entry: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("已归档聊天顶栏"); !ok {
		t.Fatalf("expected archive navigation header bar")
	}
	if !tester.HasText("Egoist") || !tester.HasText("开源社区存档通知") {
		t.Fatalf("expected both 'Egoist' and '开源社区存档通知' inside archive view")
	}
	saveSnap("light_archive_view.png", tester.Image())

	// 7. Right-click "Egoist" inside archive view -> verify "移出归档" restores it back to main list.
	archEgoistRect, ok := tester.Find("Egoist")
	if !ok {
		t.Fatalf("expected 'Egoist' inside archive view")
	}
	tester.RightClickAt(archEgoistRect.Center())
	tester.Frame()
	if !tester.HasText("移出归档") {
		t.Fatalf("expected archived dialog context menu to show '移出归档'")
	}
	if err := tester.Click("移出归档"); err != nil {
		t.Fatalf("click '移出归档': %v", err)
	}
	tester.Frame()

	if err := tester.Click("退出归档列表"); err != nil {
		t.Fatalf("click back from archive view: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("Egoist"); !ok {
		t.Fatalf("expected 'Egoist' restored in main '所有聊天' list after unarchiving")
	}

	// 8. Verify right-click Pin & Mute toggle updates dialog row state cleanly.
	egoistRect, _ = tester.Find("Egoist")
	tester.RightClickAt(egoistRect.Center())
	tester.Frame()
	if err := tester.Click("置顶会话"); err != nil {
		t.Fatalf("click '置顶会话': %v", err)
	}
	tester.Frame()
	if !tester.HasText("📌 Egoist") {
		t.Fatalf("expected pinned prefix '📌 Egoist' after pinning via context menu")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
