package tgview_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

func saveJoinSnap(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	dir := os.Getenv("TELEGRAMGO_JOIN_SNAP_DIR")
	if dir == "" || img == nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create join snapshot %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode join snapshot %s: %v", name, err)
	}
}

func TestUIEnterNewGroupShowsJoinButtonAndTransitionsToComposer(t *testing.T) {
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

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.Connection.Peek() == domain.ConnConnected && len(mgr.State.Dialogs.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Enter a new public supergroup via t.me/go_native_ui -> bottom bar shows "加入群组" instead of text composer.
	if !mgr.OpenTGLink("t.me/go_native_ui") {
		t.Fatalf("expected OpenTGLink to recognize t.me/go_native_ui")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("加入当前群组"); ok && tester.HasText("群组 · 128 位成员 · 未加入") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	joinRect, ok := tester.Find("加入当前群组")
	if !ok || joinRect.W < 180 || joinRect.H < 36 {
		t.Fatalf("expected visible bottom Join Group button '加入当前群组', got ok=%v rect=%+v", ok, joinRect)
	}
	composerRect, ok := tester.Find("消息输入栏")
	if !ok || composerRect.H != 62 {
		t.Fatalf("expected bottom composer slot '消息输入栏' H=62 while showing join bar, got ok=%v rect=%+v", ok, composerRect)
	}
	if _, hasInput := tester.Find("消息输入框"); hasInput {
		t.Fatalf("expected message text input to be replaced by Join button while unjoined")
	}
	if !tester.HasText("加入群组") || !tester.HasText("未加入") {
		t.Fatalf("expected '加入群组' button text and '未加入' indicator in UI")
	}

	saveJoinSnap(t, "join_group_dark.png", tester.Image())

	// Also verify light theme rendering of the bottom Join bar.
	tester.SetDark(false)
	tester.Frame()
	saveJoinSnap(t, "join_group_light.png", tester.Image())
	tester.SetDark(true)
	tester.Frame()

	// 2. Open info drawer -> also displays supergroup metadata and '详情页加入群组' button.
	if err := tester.Click("会话详情"); err != nil {
		t.Fatalf("click chat info button: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("详情页加入群组"); !ok {
		t.Fatalf("expected '详情页加入群组' button inside chat info drawer")
	}
	if !tester.HasText("超级群组") {
		t.Fatalf("expected supergroup label '超级群组' inside info drawer")
	}
	saveJoinSnap(t, "join_group_info_dark.png", tester.Image())

	// 3. Click bottom '加入当前群组' button -> transitions cleanly to active member composer bar.
	if err := tester.Click("加入当前群组"); err != nil {
		t.Fatalf("click bottom Join Group button: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, hasInput := tester.Find("消息输入框"); hasInput && tester.HasText("群组 · 129 位成员") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, hasJoin := tester.Find("加入当前群组"); hasJoin {
		t.Fatalf("expected Join Group button to disappear after joining")
	}
	if _, hasInput := tester.Find("消息输入框"); !hasInput {
		t.Fatalf("expected message composer input '消息输入框' to appear immediately after joining")
	}
	if !tester.HasText("欢迎加入 @go_native_ui") {
		t.Fatalf("expected welcome message to render after joining group")
	}
	saveJoinSnap(t, "join_group_joined_dark.png", tester.Image())

	// 4. Enter an approval-required group -> shows '申请加入群组' and updates to pending approval after click.
	if !mgr.OpenTGLink("t.me/go_approval_group") {
		t.Fatalf("expected OpenTGLink to recognize t.me/go_approval_group")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("加入当前群组"); ok && tester.HasText("申请加入群组") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("申请加入群组") {
		t.Fatalf("expected '申请加入群组' button text for approval-required group")
	}
	if err := tester.Click("加入当前群组"); err != nil {
		t.Fatalf("click request-to-join button: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("已提交入群申请（等待审批）") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tester.HasText("已提交入群申请（等待审批）") {
		t.Fatalf("expected pending approval button label after requesting to join")
	}

	if disposed := tester.DisposedMemos(); len(disposed) > 0 {
		t.Fatalf("found disposed memos still referenced: %v", disposed)
	}
}
