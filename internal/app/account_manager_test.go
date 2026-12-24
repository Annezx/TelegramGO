package app_test

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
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

func writeTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 42, G: 171, B: 238, A: 255})
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create test png: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatalf("encode test png: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close test png: %v", err)
	}
	return p
}

func TestMilestone3EditDeleteMediaAndFTSSearch(t *testing.T) {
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

	// Wait for acc_work sync and seeded history (including auto-prefetched photo).
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		for _, m := range msgs {
			if m.ID == 104 && m.Media != nil && m.Media.LocalPath != "" {
				return true
			}
		}
		return false
	}, "seeded history synced and demo photo auto-prefetched")

	peer := mgr.State.ActivePeer.Peek()

	// 1. SQLite FTS5 + CJK substring search.
	ftsHits := mgr.SearchCachedMessages(peer, "SQLite")
	if len(ftsHits) == 0 {
		t.Fatalf("expected SQLite FTS5 search hit for 'SQLite'")
	}
	cjkHits := mgr.SearchCachedMessages(peer, "隐藏彩蛋剧透")
	if len(cjkHits) == 0 {
		t.Fatalf("expected SQLite CJK search hit for '隐藏彩蛋剧透'")
	}

	// 2. Edit an outgoing message (ID 102) and verify Edited() + SQLite update.
	var targetEdit domain.Message
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == 102 {
			targetEdit = m
			break
		}
	}
	if targetEdit.ID == 0 {
		t.Fatalf("expected outgoing seed message 102")
	}
	mgr.StartEdit(targetEdit)
	disp.Drain()
	mgr.State.Draft.Set("编辑后的 Milestone 3 测试消息")
	mgr.SendDraft()

	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 102 && m.Text == "编辑后的 Milestone 3 测试消息" && m.Edited() {
				return true
			}
		}
		return false
	}, "message 102 edited and marked Edited()")

	if editedHits := mgr.SearchCachedMessages(peer, "编辑后的"); len(editedHits) == 0 {
		t.Fatalf("expected edited message to be indexed in SQLite cache")
	}

	// 3. Delete message 102 and verify removal from UI state and SQLite.
	mgr.DeleteMessage(targetEdit)
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 102 {
				return false
			}
		}
		return true
	}, "message 102 deleted from message list")

	if afterDel := mgr.SearchCachedMessages(peer, "编辑后的"); len(afterDel) != 0 {
		t.Fatalf("expected deleted message 102 removed from SQLite FTS, got %d hits", len(afterDel))
	}

	// 4. Download seeded document (ID 106) and verify local cached file exists.
	var docMsg domain.Message
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == 106 {
			docMsg = m
			break
		}
	}
	if docMsg.ID == 0 || docMsg.Media == nil {
		t.Fatalf("expected seeded document message 106")
	}
	mgr.DownloadMessageMedia(docMsg)
	var downloadedPath string
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 106 && m.Media != nil && m.Media.LocalPath != "" && !m.Media.Downloading {
				downloadedPath = m.Media.LocalPath
				return true
			}
		}
		return false
	}, "document 106 downloaded to local media cache")

	if info, err := os.Stat(downloadedPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty downloaded document at %s, err=%v", downloadedPath, err)
	}

	// 5. Attach a local PNG and upload via SendDraft.
	tmpPNG := writeTestPNG(t, t.TempDir(), "upload_test.png")
	mgr.AttachFile(tmpPNG)
	disp.Drain()
	if mgr.State.PendingFileName.Peek() != "upload_test.png" || !mgr.State.PendingFileIsImg.Peek() {
		t.Fatalf("expected staged image attachment, got name=%q isImg=%v",
			mgr.State.PendingFileName.Peek(), mgr.State.PendingFileIsImg.Peek())
	}
	mgr.State.Draft.Set("附件测试说明")
	mgr.SendDraft()

	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.Text == "附件测试说明" &&
				(m.Status == domain.StatusSent || m.Status == domain.StatusRead) &&
				m.Media != nil &&
				m.Media.Kind == domain.MediaPhoto &&
				m.Media.LocalPath != "" {
				return true
			}
		}
		return false
	}, "uploaded photo attachment confirmed")
}

func TestImageAndVideoPreviewPrefetchLightboxAndGallery(t *testing.T) {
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

	// Wait for photo (104), video poster (105), and dialog avatars to auto-prefetch.
	var videoMsg domain.Message
	var avatarPath string
	waitUntil(t, disp, 2*time.Second, func() bool {
		var photoReady, videoThumbReady, avatarReady bool
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Title == "TelegramGO 核心开发组" && d.AvatarLocalPath != "" {
				avatarReady = true
				avatarPath = d.AvatarLocalPath
			}
		}
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 104 && m.Media != nil && m.Media.LocalPath != "" {
				photoReady = true
			}
			if m.ID == 105 && m.Media != nil && m.Media.ThumbLocalPath != "" {
				videoThumbReady = true
				videoMsg = m
			}
		}
		return photoReady && videoThumbReady && avatarReady
	}, "photo image, video poster thumbnail, and dialog avatar auto-prefetched")

	if info, err := os.Stat(avatarPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty dialog avatar file at %s, err=%v", avatarPath, err)
	}

	if info, err := os.Stat(videoMsg.Media.ThumbLocalPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty video poster thumbnail at %s, err=%v", videoMsg.Media.ThumbLocalPath, err)
	}

	// Open video lightbox before video file is cached: should auto-download and populate LightboxPath.
	mgr.OpenMediaLightbox(videoMsg)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxOpen.Peek() &&
			mgr.State.LightboxKind.Peek() == domain.MediaVideo &&
			!mgr.State.LightboxDownloading.Peek() &&
			mgr.State.LightboxPath.Peek() != ""
	}, "video lightbox auto-downloaded video file")

	videoPath := mgr.State.LightboxPath.Peek()
	if info, err := os.Stat(videoPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected downloaded video file at %s, err=%v", videoPath, err)
	}

	// Navigate previous in gallery -> switches to photo 104.
	mgr.NavigateLightbox(-1)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxKind.Peek() == domain.MediaPhoto &&
			mgr.State.LightboxMsgKey.Peek() == 104
	}, "navigate lightbox to previous photo")

	// Navigate next -> switches back to video 105.
	mgr.NavigateLightbox(1)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxKind.Peek() == domain.MediaVideo &&
			mgr.State.LightboxMsgKey.Peek() == 105
	}, "navigate lightbox back to video")

	mgr.CloseLightbox()
	disp.Drain()

	// Stage the downloaded animated GIF video in composer and verify async first-frame thumbnail extraction.
	mgr.AttachFile(videoPath)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.PendingFileIsVideo.Peek() && mgr.State.PendingFileThumb.Peek() != ""
	}, "staged video thumbnail extracted asynchronously")
}
