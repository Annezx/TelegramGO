package tgview_test

import (
	"image"
	"image/color"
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

func saveDockSnap(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	dir := os.Getenv("TELEGRAMGO_DOCK_SNAP_DIR")
	if dir == "" || img == nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create dock snapshot %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode dock snapshot %s: %v", name, err)
	}
}

func TestUISidebarFloatingDockContactsChatsAndProfileEditor(t *testing.T) {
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

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.Connection.Peek() == domain.ConnConnected && len(mgr.State.Dialogs.Peek()) > 0 {
			// Wait until active account avatar downloads so the floating dock's right avatar renders an actual image.
			accs := mgr.State.Accounts.Peek()
			if len(accs) > 0 && accs[0].AvatarLocalPath != "" {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	tester.Frame()

	// 1. Default tab is Chats (middle button); unified account switcher sits at the very top (58 DIP)
	// with integrated live connection status, and the floating dock hovers at the bottom of the sidebar.
	if got := mgr.State.SidebarTab.Peek(); got != domain.SidebarTabChats {
		t.Fatalf("expected default SidebarTab=Chats, got %v", got)
	}
	dockEl, ok := tester.Find("侧边栏悬浮导航")
	if !ok {
		t.Fatalf("expected floating dock '侧边栏悬浮导航'")
	}
	topBarEl, ok := tester.Find("账号切换栏")
	if !ok {
		t.Fatalf("expected top account switcher bar '账号切换栏'")
	}
	if topBarEl.Y != 0 || topBarEl.H != 58 {
		t.Fatalf("expected top account switcher bar at Y=0 H=58, got %+v", topBarEl)
	}
	if !tester.HasText("活跃在线") {
		t.Fatalf("expected live account connection status '活跃在线' integrated into top account bar")
	}
	if dockEl.Y <= topBarEl.Y+topBarEl.H || dockEl.Y+dockEl.H < 750 {
		t.Fatalf("expected floating dock hovering near bottom of 820px sidebar, got %+v", dockEl)
	}
	contactsBtn, ok1 := tester.Find("联系人")
	chatsBtn, ok2 := tester.Find("会话")
	profileBtn, ok3 := tester.Find("账号设置")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("expected all 3 floating dock buttons (联系人=%v, 会话=%v, 账号设置=%v)", ok1, ok2, ok3)
	}
	if !(contactsBtn.X < chatsBtn.X && chatsBtn.X < profileBtn.X) {
		t.Fatalf("expected left-to-right order 联系人 < 会话 < 账号设置, got X=%.1f, %.1f, %.1f",
			contactsBtn.X, chatsBtn.X, profileBtn.X)
	}

	// Capture Chats tab in Light & Dark modes, plus downward Account List popover.
	saveDockSnap(t, "dock_chats_light.png", tester.Image())
	mgr.SetThemeMode(domain.ThemeDark)
	tester.Frame()
	saveDockSnap(t, "dock_chats_dark.png", tester.Image())
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("open downward account popover: %v", err)
	}
	tester.Frame()
	saveDockSnap(t, "dock_top_popover_dark.png", tester.Image())
	if err := tester.Click("切换账号"); err != nil {
		t.Fatalf("close downward account popover: %v", err)
	}
	tester.Frame()

	// 2. Click left button ("联系人") -> loads contact list, supports search, and clicking a contact opens chat!
	if err := tester.Click("联系人"); err != nil {
		t.Fatalf("click '联系人' floating button: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.ContactsLoading.Peek() && len(mgr.State.Contacts.Peek()) >= 4 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tester.Frame()
	if got := mgr.State.SidebarTab.Peek(); got != domain.SidebarTabContacts {
		t.Fatalf("expected SidebarTabContacts, got %v", got)
	}
	if len(mgr.State.Contacts.Peek()) < 4 {
		t.Fatalf("expected mock contacts loaded, got %d", len(mgr.State.Contacts.Peek()))
	}
	if !tester.HasText("Maya Lin") || !tester.HasText("Kenji Sato") {
		t.Fatalf("expected contacts 'Maya Lin' and 'Kenji Sato' visible in Contacts view")
	}
	saveDockSnap(t, "dock_contacts_dark.png", tester.Image())

	// Filter contacts by search query.
	mgr.State.ContactSearchQuery.Set("Maya")
	tester.Frame()
	if !tester.HasText("Maya Lin") || tester.HasText("Kenji Sato") {
		t.Fatalf("expected contact search 'Maya' to filter to Maya Lin only")
	}

	// Click contact "Maya Lin" (not initially in dialogs) -> opens conversation immediately in right pane.
	if err := tester.Click("联系人 Maya Lin"); err != nil {
		t.Fatalf("click contact 'Maya Lin': %v", err)
	}
	tester.Frame()
	if got := mgr.State.ActivePeer.Peek(); got != (domain.PeerKey{Type: domain.PeerUser, ID: 2010}) {
		t.Fatalf("expected ActivePeer switched to Maya Lin (user:2010), got %v", got)
	}
	mgr.State.ContactSearchQuery.Set("")
	tester.Frame()

	// 3. Click right button ("账号设置") -> loads profile editor with current account data and allows editing & saving!
	if err := tester.Click("账号设置"); err != nil {
		t.Fatalf("click '账号设置' floating button: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.ProfileLoading.Peek() && mgr.State.ProfileFirstName.Peek() == "Alex" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tester.Frame()
	if got := mgr.State.SidebarTab.Peek(); got != domain.SidebarTabProfile {
		t.Fatalf("expected SidebarTabProfile, got %v", got)
	}
	if !tester.HasText("编辑个人资料") {
		t.Fatalf("expected '编辑个人资料' card in Account Settings view")
	}
	saveDockSnap(t, "dock_profile_dark.png", tester.Image())

	// Edit FirstName, LastName, Username, Bio and click "保存个人资料".
	mgr.State.ProfileFirstName.Set("Alex")
	mgr.State.ProfileLastName.Set("GoDev")
	mgr.State.ProfileUsername.Set("alex_godev")
	mgr.State.ProfileBio.Set("Building TelegramGO with Liquid Glass UI")
	tester.Frame()

	if err := tester.Click("保存个人资料"); err != nil {
		t.Fatalf("click '保存个人资料': %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.ProfileSaving.Peek() && mgr.State.ProfileNotice.Peek() == "个人资料已更新" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tester.Frame()
	if got := mgr.State.ProfileNotice.Peek(); got != "个人资料已更新" {
		t.Fatalf("expected ProfileNotice='个人资料已更新', got %q (err=%q)", got, mgr.State.ProfileError.Peek())
	}

	// Verify updated profile persisted to accounts.json and reflected in top header & bottom bar.
	snap := reg.Snapshot()
	var saved domain.AccountProfile
	for _, a := range snap.Accounts {
		if a.ID == "acc_work" {
			saved = a
			break
		}
	}
	if saved.DisplayName() != "Alex GoDev" || saved.Username != "alex_godev" || saved.Bio != "Building TelegramGO with Liquid Glass UI" {
		t.Fatalf("expected updated profile persisted to registry, got %+v", saved)
	}
	if !tester.HasText("Alex GoDev") {
		t.Fatalf("expected updated display name 'Alex GoDev' visible immediately in UI")
	}

	// Upload a new avatar image and verify AvatarLocalPath updates.
	avatarSrc := filepath.Join(t.TempDir(), "new_avatar.png")
	avatarImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			avatarImg.SetRGBA(x, y, color.RGBA{R: 34, G: 197, B: 94, A: 255})
		}
	}
	f, err := os.Create(avatarSrc)
	if err != nil {
		t.Fatalf("create test avatar: %v", err)
	}
	_ = png.Encode(f, avatarImg)
	_ = f.Close()

	prevAvatarKey := saved.AvatarFileKey
	mgr.UploadSelfAvatar(avatarSrc)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.ProfileSaving.Peek() && mgr.State.ProfileNotice.Peek() == "头像已更新" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := mgr.State.ProfileNotice.Peek(); got != "头像已更新" {
		t.Fatalf("expected ProfileNotice='头像已更新', got %q (err=%q)", got, mgr.State.ProfileError.Peek())
	}
	snapAfterAvatar := reg.Snapshot()
	for _, a := range snapAfterAvatar.Accounts {
		if a.ID == "acc_work" {
			if a.AvatarFileKey == prevAvatarKey || a.AvatarLocalPath == "" {
				t.Fatalf("expected new avatar cached & persisted, prevKey=%q got=%+v", prevAvatarKey, a)
			}
		}
	}

	// Capture Light mode profile editor as well.
	mgr.SetThemeMode(domain.ThemeLight)
	tester.Frame()
	saveDockSnap(t, "dock_profile_light.png", tester.Image())

	// 4. Click middle button ("会话") -> switches back cleanly to Chats list with Maya Lin now present!
	if err := tester.Click("会话"); err != nil {
		t.Fatalf("click '会话' floating button: %v", err)
	}
	tester.Frame()
	if got := mgr.State.SidebarTab.Peek(); got != domain.SidebarTabChats {
		t.Fatalf("expected SidebarTabChats after clicking '会话', got %v", got)
	}
	if _, ok := tester.Find("会话列表"); !ok {
		t.Fatalf("expected '会话列表' back in view")
	}
	if !tester.HasText("Maya Lin") {
		t.Fatalf("expected newly opened contact chat 'Maya Lin' in Chats list")
	}

	// Verify zero memo leaks across multiple tab switches.
	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
