package app_test

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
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

	downloadsDir := t.TempDir()
	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		DownloadsDir:    downloadsDir,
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
	if filepath.Dir(downloadedPath) != downloadsDir || filepath.Base(downloadedPath) != "TelegramGO_Milestone3_Architecture.md" {
		t.Fatalf("expected document saved directly in DownloadsDir (%s) with original name, got %s", downloadsDir, downloadedPath)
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

func TestBotMenuCallbacksAndTGShortLinks(t *testing.T) {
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

	botPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2005}
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == botPeer && d.IsBot {
				return true
			}
		}
		return false
	}, "seeded demo bot dialog synced")

	// Select demo bot and verify BotInfo (7 commands + WebView menu button) and ReplyKeyboard load.
	mgr.SelectPeer(botPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		bi := mgr.State.ActiveBotInfo.Peek()
		kb := mgr.State.ReplyKeyboard.Peek()
		return bi != nil &&
			len(bi.Commands) >= 7 &&
			bi.MenuButton != nil &&
			bi.MenuButton.Kind == domain.BotMenuWebView &&
			kb != nil &&
			len(kb.Rows) == 2 &&
			mgr.State.ShowReplyKeyboard.Peek()
	}, "bot info and reply keyboard loaded")

	// Find message 501 with inline keyboard markup.
	var inlineMsg domain.Message
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == 501 {
			inlineMsg = m
			break
		}
	}
	if inlineMsg.ID == 0 || inlineMsg.ReplyMarkup == nil || inlineMsg.ReplyMarkup.Kind != domain.MarkupInline {
		t.Fatalf("expected seeded bot inline keyboard message 501")
	}

	// 1. Inline callback ("status") -> BotNotice toast.
	mgr.PressInlineButton(inlineMsg, inlineMsg.ReplyMarkup.Rows[0][0], nil, nil)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return strings.Contains(mgr.State.BotNotice.Peek(), "DC5 在线")
	}, "status callback answer notice")

	// 2. Inline callback ("checkin") -> bot sends new reply message.
	mgr.PressInlineButton(inlineMsg, inlineMsg.ReplyMarkup.Rows[0][1], nil, nil)
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if strings.Contains(m.Text, "签到成功") {
				return true
			}
		}
		return false
	}, "checkin callback bot reply")

	// 3. Inline Copy button -> copies invitation code.
	var copied string
	mgr.PressInlineButton(inlineMsg, inlineMsg.ReplyMarkup.Rows[1][1], nil, func(text string) {
		copied = text
	})
	disp.Drain()
	if copied != "TG-GO-2026" {
		t.Fatalf("expected inline copy button to copy 'TG-GO-2026', got %q", copied)
	}

	// 4. Inline SwitchInline button -> prefills composer draft.
	mgr.PressInlineButton(inlineMsg, inlineMsg.ReplyMarkup.Rows[2][1], nil, nil)
	disp.Drain()
	if got := mgr.State.Draft.Peek(); got != "@telegramgo_bot status " {
		t.Fatalf("expected SwitchInline draft '@telegramgo_bot status ', got %q", got)
	}

	// 5. /hide command hides bottom reply keyboard; /keyboard brings it back; toggle collapses/expands.
	mgr.SendBotCommand("hide")
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ReplyKeyboard.Peek() == nil && !mgr.State.ShowReplyKeyboard.Peek()
	}, "/hide removes reply keyboard")

	mgr.SendBotCommand("keyboard")
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ReplyKeyboard.Peek() != nil && mgr.State.ShowReplyKeyboard.Peek()
	}, "/keyboard restores reply keyboard")

	mgr.ToggleReplyKeyboard()
	disp.Drain()
	if mgr.State.ShowReplyKeyboard.Peek() {
		t.Fatalf("expected ToggleReplyKeyboard to collapse keyboard")
	}
	mgr.ToggleReplyKeyboard()
	disp.Drain()
	if !mgr.State.ShowReplyKeyboard.Peek() {
		t.Fatalf("expected second ToggleReplyKeyboard to re-expand keyboard")
	}

	// 6. TG short link: t.me/<channel>/<postID> jumps and highlights target message.
	if !mgr.OpenTGLink("https://t.me/go_mtproto_news/302") {
		t.Fatalf("expected OpenTGLink to recognize t.me channel post URL")
	}
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ActivePeer.Peek() == (domain.PeerKey{Type: domain.PeerChannel, ID: 2003}) &&
			mgr.State.HighlightedMsgID.Peek() == 302
	}, "jump to @go_mtproto_news post 302")

	// 7. TG short link: t.me/<bot>?start=promo42 starts bot with deep-link parameter.
	if !mgr.OpenTGLink("https://t.me/telegramgo_bot?start=promo42") {
		t.Fatalf("expected OpenTGLink to recognize bot start link")
	}
	waitUntil(t, disp, 2*time.Second, func() bool {
		if mgr.State.ActivePeer.Peek() != botPeer {
			return false
		}
		for _, m := range mgr.State.Messages.Peek() {
			if strings.Contains(m.Text, "promo42") {
				return true
			}
		}
		return false
	}, "bot deep-link start parameter processed")

	// 8. TG short link: tg://join?invite=TelegramGO_VIP previews and joins private group.
	if !mgr.OpenTGLink("tg://join?invite=TelegramGO_VIP") {
		t.Fatalf("expected OpenTGLink to recognize tg://join invite")
	}
	waitUntil(t, disp, 2*time.Second, func() bool {
		info := mgr.State.InviteInfo.Peek()
		return mgr.State.InviteModalOpen.Peek() &&
			!mgr.State.InviteLoading.Peek() &&
			info != nil &&
			info.Title == "TelegramGO 内测交流群"
	}, "invite preview modal populated")

	mgr.ConfirmJoinInvite()
	waitUntil(t, disp, 2*time.Second, func() bool {
		if mgr.State.InviteModalOpen.Peek() {
			return false
		}
		active := mgr.State.ActivePeer.Peek()
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == active && d.Title == "TelegramGO 内测交流群" {
				return true
			}
		}
		return false
	}, "confirmed invite join and opened private group")

	// 9. TG short link: tg://socks pre-fills proxy settings and opens Settings modal.
	if !mgr.OpenTGLink("tg://socks?server=127.0.0.1&port=1080&user=demo&pass=secret") {
		t.Fatalf("expected OpenTGLink to recognize tg://socks proxy link")
	}
	disp.Drain()
	if !mgr.State.ShowSettings.Peek() ||
		mgr.State.ProxyTypeInput.Peek() != string(domain.ProxySOCKS5) ||
		mgr.State.ProxyHostInput.Peek() != "127.0.0.1" ||
		mgr.State.ProxyPortInput.Peek() != "1080" ||
		mgr.State.ProxyUserInput.Peek() != "demo" ||
		mgr.State.ProxyPassInput.Peek() != "secret" {
		t.Fatalf("unexpected proxy prefill state: open=%v type=%q host=%q port=%q user=%q",
			mgr.State.ShowSettings.Peek(), mgr.State.ProxyTypeInput.Peek(),
			mgr.State.ProxyHostInput.Peek(), mgr.State.ProxyPortInput.Peek(), mgr.State.ProxyUserInput.Peek())
	}

	// 10. TG short link: t.me/share/url fills composer draft.
	if !mgr.OpenTGLink("https://t.me/share/url?url=https://mygo.run&text=Hi") {
		t.Fatalf("expected OpenTGLink to recognize t.me/share/url")
	}
	disp.Drain()
	if got := mgr.State.Draft.Peek(); got != "https://mygo.run Hi" {
		t.Fatalf("expected share link draft 'https://mygo.run Hi', got %q", got)
	}

	// 11. TG short link: unknown username resolves via ResolveUsername and opens dialog.
	if !mgr.OpenTGLink("t.me/go_native_ui") {
		t.Fatalf("expected OpenTGLink to recognize bare t.me/username")
	}
	waitUntil(t, disp, 2*time.Second, func() bool {
		active := mgr.State.ActivePeer.Peek()
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == active && d.Username == "go_native_ui" {
				return true
			}
		}
		return false
	}, "resolved unknown t.me/go_native_ui username")
}

func TestVoiceMessageRecordingPlaybackAndSeek(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	tone := audiocapture.NewToneBackend(440, 0.35, audiocapture.Format{SampleRate: 24000, Channels: 1}, 0, true)

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		AudioBackend:    tone,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()

	// Find Egoist dialog which holds the seeded voice message (ID 204).
	var egoistPeer domain.PeerKey
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Title == "Egoist" {
				egoistPeer = d.Peer
				return true
			}
		}
		return false
	}, "Egoist dialog loaded")

	mgr.SelectPeer(egoistPeer)
	var voiceMsg domain.Message
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.Media != nil && m.Media.Kind == domain.MediaVoice {
				voiceMsg = m
				return true
			}
		}
		return false
	}, "seeded voice message loaded")

	if len(voiceMsg.Media.Waveform) == 0 {
		t.Fatalf("expected seeded voice message to carry 5-bit packed waveform bytes")
	}

	// 1. TogglePlayVoice auto-downloads the Ogg Opus clip and starts playback.
	mgr.TogglePlayVoice(voiceMsg)
	waitUntil(t, disp, 3*time.Second, func() bool {
		return mgr.State.PlayingVoiceKey.Peek() == voiceMsg.StableKey() &&
			mgr.State.PlayingVoiceActive.Peek() &&
			mgr.State.PlayingVoiceDur.Peek() > 2.0
	}, "voice message downloaded and playing")

	// 2. Cycle playback speed 1x -> 1.5x -> 2x -> 1x.
	mgr.CycleVoiceSpeed()
	disp.Drain()
	if got := mgr.State.PlayingVoiceSpeed.Peek(); got != 1.5 {
		t.Fatalf("expected speed 1.5x, got %v", got)
	}
	mgr.CycleVoiceSpeed()
	disp.Drain()
	if got := mgr.State.PlayingVoiceSpeed.Peek(); got != 2.0 {
		t.Fatalf("expected speed 2.0x, got %v", got)
	}
	mgr.CycleVoiceSpeed()
	disp.Drain()
	if got := mgr.State.PlayingVoiceSpeed.Peek(); got != 1.0 {
		t.Fatalf("expected speed 1.0x, got %v", got)
	}

	// 3. Seek to 50% of waveform and confirm position jumps.
	mgr.SeekVoice(voiceMsg, 0.5)
	waitUntil(t, disp, 1*time.Second, func() bool {
		return mgr.State.PlayingVoicePos.Peek() >= 1.2
	}, "voice seek updated playback position")

	// 4. Pause playback cleanly.
	mgr.TogglePlayVoice(voiceMsg)
	waitUntil(t, disp, 1*time.Second, func() bool {
		return !mgr.State.PlayingVoiceActive.Peek()
	}, "voice playback paused")

	// 5. Start live microphone recording (must stop active playback and stream levels).
	initialCount := len(mgr.State.Messages.Peek())
	mgr.StartVoiceRecording()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.RecordingVoice.Peek() &&
			mgr.State.PlayingVoiceKey.Peek() == 0 &&
			mgr.State.RecordingDuration.Peek() >= 0.25 &&
			len(mgr.State.RecordingLevels.Peek()) == 28
	}, "live voice recording captured frames and rolling waveform levels")

	// 6. Finish recording, encode Ogg Opus + 5-bit waveform, and upload voice message.
	mgr.FinishAndSendVoiceRecording()
	var sentVoice domain.Message
	waitUntil(t, disp, 4*time.Second, func() bool {
		if mgr.State.RecordingVoice.Peek() {
			return false
		}
		msgs := mgr.State.Messages.Peek()
		if len(msgs) <= initialCount {
			return false
		}
		last := msgs[len(msgs)-1]
		if last.Outgoing && last.Status == domain.StatusSent && last.Media != nil && last.Media.Kind == domain.MediaVoice {
			sentVoice = last
			return true
		}
		return false
	}, "recorded Ogg Opus voice message uploaded and confirmed")

	if sentVoice.Media.LocalPath == "" || !strings.HasSuffix(sentVoice.Media.LocalPath, ".ogg") {
		t.Fatalf("expected local .ogg voice path, got %q", sentVoice.Media.LocalPath)
	}
	if _, err := os.Stat(sentVoice.Media.LocalPath); err != nil {
		t.Fatalf("expected encoded .ogg file on disk: %v", err)
	}
	if len(sentVoice.Media.Waveform) == 0 || sentVoice.Media.Duration < 0.2 {
		t.Fatalf("unexpected encoded voice metadata: dur=%v waveformLen=%d", sentVoice.Media.Duration, len(sentVoice.Media.Waveform))
	}

	// 7. Starting and cancelling a recording must discard without adding a message.
	countAfterSend := len(mgr.State.Messages.Peek())
	mgr.StartVoiceRecording()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.RecordingVoice.Peek() && mgr.State.RecordingDuration.Peek() >= 0.1
	}, "second voice recording started")
	mgr.CancelVoiceRecording()
	waitUntil(t, disp, 1*time.Second, func() bool {
		return !mgr.State.RecordingVoice.Peek()
	}, "voice recording canceled")
	time.Sleep(80 * time.Millisecond)
	disp.Drain()
	if got := len(mgr.State.Messages.Peek()); got != countAfterSend {
		t.Fatalf("expected cancel to add 0 messages, got %d vs %d", got, countAfterSend)
	}
}

type gatedAuthBackend struct {
	backend.Backend
	connectDelay time.Duration
	connectFail  error
	qrNeeds2FA   bool

	mu        sync.Mutex
	connected bool
}

func (g *gatedAuthBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	if g.connectDelay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(g.connectDelay):
		}
	}
	if g.connectFail != nil {
		return g.connectFail
	}
	g.mu.Lock()
	g.connected = true
	g.mu.Unlock()
	return g.Backend.Connect(ctx, onEvent)
}

func (g *gatedAuthBackend) SendCode(ctx context.Context, phone string) (domain.SentCodeInfo, error) {
	g.mu.Lock()
	ok := g.connected
	g.mu.Unlock()
	if !ok {
		return domain.SentCodeInfo{}, errors.New("MTProto 客户端尚未连接")
	}
	return g.Backend.SendCode(ctx, phone)
}

func (g *gatedAuthBackend) StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (bool, string, *domain.AccountProfile, error) {
	g.mu.Lock()
	ok := g.connected
	g.mu.Unlock()
	if !ok {
		return false, "", nil, errors.New("MTProto 客户端尚未连接")
	}
	if g.qrNeeds2FA {
		if onToken != nil {
			onToken("tg://login?token=qr_2fa_demo", time.Now().Add(30*time.Second))
		}
		select {
		case <-ctx.Done():
			return false, "", nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
		return true, "QR 云密码提示", nil, nil
	}
	return g.Backend.StartQRLogin(ctx, onToken)
}

func TestSubmitPhoneAndQRWaitForMTProtoConnect(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	baseFactory := mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false))

	var mu sync.Mutex
	failNextConnect := true
	qrNeeds2FA := false

	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		fail := failNextConnect
		failNextConnect = false
		need2FA := qrNeeds2FA
		mu.Unlock()
		var failErr error
		if fail {
			failErr = errors.New("proxy dial refused")
		}
		return &gatedAuthBackend{
			Backend:      base,
			connectDelay: 80 * time.Millisecond,
			connectFail:  failErr,
			qrNeeds2FA:   need2FA,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 0,
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	// 1. First dial fails cleanly with the real error and discards the dead pendingAuth session.
	mgr.OpenAddAccountModal()
	disp.Drain()
	mgr.State.AuthPhone.Set("+86 13800138000")
	mgr.SubmitPhone()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return !mgr.State.AuthLoading.Peek() && strings.Contains(mgr.State.AuthError.Peek(), "proxy dial refused")
	}, "early connect error surfaced cleanly")

	// 2. Next SubmitPhone creates a fresh session, waits for the 80ms MTProto connect, and succeeds on FIRST click!
	mgr.SubmitPhone()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return !mgr.State.AuthLoading.Peek() && mgr.State.AuthStep.Peek() == domain.AuthStepCode
	}, "SubmitPhone succeeded on first click after waiting for slow Connect")
	if got := mgr.State.AuthError.Peek(); got != "" {
		t.Fatalf("unexpected AuthError on first-click SubmitPhone: %q", got)
	}

	// 3. QR login on a brand-new slow-connecting session also waits cleanly and handles 2FA password step.
	mgr.CancelPendingAuth()
	disp.Drain()
	mu.Lock()
	qrNeeds2FA = true
	mu.Unlock()

	mgr.OpenAddAccountModal()
	disp.Drain()
	mgr.StartQRAuth()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.AuthStep.Peek() == domain.AuthStepPassword &&
			mgr.State.AuthPasswordHint.Peek() == "QR 云密码提示" &&
			!mgr.State.AuthLoading.Peek()
	}, "QR login waited for MTProto connect and transitioned cleanly to 2FA password step")
}

type longHistoryBackend struct {
	backend.Backend
	mu           sync.Mutex
	extraDialogs []domain.Dialog
	extraMsgs    map[string][]domain.Message
	markedRead   map[string]int64
}

func (b *longHistoryBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	return b.Backend.Connect(ctx, func(ev domain.Event) {
		if ev.Kind == domain.EventDialogsSynced {
			b.mu.Lock()
			ev.Dialogs = append(append([]domain.Dialog(nil), ev.Dialogs...), b.extraDialogs...)
			b.mu.Unlock()
		}
		if onEvent != nil {
			onEvent(ev)
		}
	})
}

func (b *longHistoryBackend) LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error) {
	base, err := b.Backend.LoadDialogs(ctx, limit)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append(base, b.extraDialogs...), nil
}

func (b *longHistoryBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	return b.LoadHistoryWithOffset(ctx, peer, offsetID, 0, limit)
}

func (b *longHistoryBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	b.mu.Lock()
	msgs, ok := b.extraMsgs[peer.String()]
	b.mu.Unlock()
	if !ok {
		return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
	}
	if limit <= 0 {
		limit = 40
	}
	desc := make([]domain.Message, len(msgs))
	for i := range msgs {
		desc[i] = msgs[len(msgs)-1-i]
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

func (b *longHistoryBackend) MarkRead(ctx context.Context, peer domain.PeerKey, maxID int64) error {
	b.mu.Lock()
	if b.markedRead == nil {
		b.markedRead = make(map[string]int64)
	}
	if maxID > b.markedRead[peer.String()] {
		b.markedRead[peer.String()] = maxID
	}
	for i := range b.extraDialogs {
		if b.extraDialogs[i].Peer == peer && maxID > b.extraDialogs[i].ReadInboxMaxID {
			b.extraDialogs[i].ReadInboxMaxID = maxID
			if maxID >= b.extraDialogs[i].LastMessageID {
				b.extraDialogs[i].UnreadCount = 0
			}
		}
	}
	b.mu.Unlock()
	return b.Backend.MarkRead(ctx, peer, maxID)
}

func makeSeededLongChat(peer domain.PeerKey, title string, total int, readMax int) (domain.Dialog, []domain.Message) {
	baseTime := time.Now().Add(-time.Duration(total) * time.Minute)
	msgs := make([]domain.Message, 0, total)
	for i := 1; i <= total; i++ {
		st := domain.StatusSent
		if i <= readMax {
			st = domain.StatusRead
		}
		msgs = append(msgs, domain.Message{
			ID:         int64(i),
			Peer:       peer,
			SenderName: "Member",
			Outgoing:   false,
			Date:       baseTime.Add(time.Duration(i) * time.Minute),
			Text:       "历史消息 #" + strings.TrimSpace(time.Duration(0).String()[:0]) + string([]byte{}) + fmtInt(i),
			Status:     st,
		})
	}
	dlg := domain.Dialog{
		Peer:            peer,
		Title:           title,
		AvatarColor:     "#007AFF",
		MemberCount:     320,
		LastMessageID:   int64(total),
		LastMessageText: msgs[len(msgs)-1].Text,
		LastMessageAt:   msgs[len(msgs)-1].Date,
		UnreadCount:     total - readMax,
		ReadInboxMaxID:  int64(readMax),
	}
	return dlg, msgs
}

func fmtInt(n int) string {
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

func TestUnreadAnchorPositioningAndBidirectionalHistoryPagination(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	longPeer := domain.PeerKey{Type: domain.PeerChannel, ID: 9001}
	longDlg, longMsgs := makeSeededLongChat(longPeer, "长历史大群", 120, 60)

	baseFactory := mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false))
	var activeBackend *longHistoryBackend
	factory := func(cfg backend.Config) (backend.Backend, error) {
		b, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		lb := &longHistoryBackend{
			Backend:      b,
			extraDialogs: []domain.Dialog{longDlg},
			extraMsgs:    map[string][]domain.Message{longPeer.String(): longMsgs},
		}
		activeBackend = lb
		return lb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == longPeer {
				return true
			}
		}
		return false
	}, "long history dialog synced")

	// 1. SelectPeer on dialog with 60 unread messages (ReadInboxMaxID=60) must center around 60, NOT jump to 120!
	mgr.SelectPeer(longPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return len(msgs) >= 40 && mgr.State.UnreadFirstMsgID.Peek() == 61
	}, "centered unread window loaded around ReadInboxMaxID=60")

	if req := mgr.State.ChatScrollReq.Peek(); req.TargetID != 61 || req.Peer != longPeer {
		t.Fatalf("expected scroll request targeting first unread #61, got %+v", req)
	}
	if !mgr.State.HasMoreHistory.Peek() || !mgr.State.HasNewerHistory.Peek() {
		t.Fatalf("expected both older and newer pages available: older=%v newer=%v",
			mgr.State.HasMoreHistory.Peek(), mgr.State.HasNewerHistory.Peek())
	}
	initialMsgs := mgr.State.Messages.Peek()
	initialOldest := initialMsgs[0].ID
	if initialOldest <= 1 || initialMsgs[len(initialMsgs)-1].ID >= 120 {
		t.Fatalf("expected centered window strictly between 1 and 120, got [%d..%d]",
			initialOldest, initialMsgs[len(initialMsgs)-1].ID)
	}

	// 2. LoadOlderHistory prepends older messages with HoldPlace=true without losing existing messages.
	mgr.LoadOlderHistory()
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return len(msgs) > len(initialMsgs) && msgs[0].ID < initialOldest && !mgr.State.LoadingOlderHistory.Peek()
	}, "first older history page prepended")
	if req := mgr.State.ChatScrollReq.Peek(); !req.HoldPlace {
		t.Fatalf("expected HoldPlace scroll request when prepending older messages, got %+v", req)
	}

	// Load remaining older page down to message #1 -> HasMoreHistory becomes false.
	mgr.LoadOlderHistory()
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return len(msgs) > 0 && msgs[0].ID == 1 && !mgr.State.HasMoreHistory.Peek()
	}, "reached oldest message #1")

	// 3. LoadNewerHistory appends newer unread messages up to #120 -> HasNewerHistory becomes false.
	mgr.LoadNewerHistory()
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return len(msgs) == 120 && msgs[len(msgs)-1].ID == 120 && !mgr.State.HasNewerHistory.Peek()
	}, "loaded newer messages all the way to #120")

	// 4. Mark all read, leave dialog and re-enter: contiguous cached older messages (#1..#70) MUST NOT be overwritten!
	mgr.MarkVisibleRead(longPeer, 120, true)
	waitUntil(t, disp, 2*time.Second, func() bool {
		activeBackend.mu.Lock()
		got := activeBackend.markedRead[longPeer.String()]
		activeBackend.mu.Unlock()
		return got == 120
	}, "MarkRead(120) sent")

	otherPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2002}
	mgr.SelectPeer(otherPeer)
	disp.Drain()
	mgr.SelectPeer(longPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		msgs := mgr.State.Messages.Peek()
		return mgr.State.ActivePeer.Peek() == longPeer && len(msgs) == 120 && msgs[0].ID == 1 && msgs[len(msgs)-1].ID == 120
	}, "re-entering dialog preserved all 120 contiguous cached messages without overwriting older history")
}

func TestDialogArchiveContextActionsAndFolderFilters(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return len(mgr.State.Dialogs.Peek()) >= 5 && len(mgr.State.DialogFilters.Peek()) >= 3
	}, "dialogs and default folder filters synced")

	findDlg := func(peer domain.PeerKey) (domain.Dialog, bool) {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == peer {
				return d, true
			}
		}
		return domain.Dialog{}, false
	}

	// Verify default macOS Telegram folders match expected dialogs & unread badge summaries.
	filters := mgr.State.DialogFilters.Peek()
	if filters[0].Title != "所有聊天" || filters[1].Title != "未读" || filters[2].Title != "机器人" {
		t.Fatalf("unexpected default folder titles: %+v", filters)
	}
	dialogs := mgr.State.Dialogs.Peek()
	unreadChats, hasUnmuted := filters[1].UnreadSummary(dialogs)
	if unreadChats < 2 || !hasUnmuted {
		t.Fatalf("expected unread folder to have >=2 unmuted unread chats, got count=%d hasUnmuted=%v", unreadChats, hasUnmuted)
	}
	botUnread, _ := filters[2].UnreadSummary(dialogs)
	if botUnread != 1 {
		t.Fatalf("expected bot folder to have 1 unread bot chat, got %d", botUnread)
	}

	egoistPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2002}
	savedPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2004}

	// 1. Archive & Unarchive dialog.
	mgr.SetDialogArchived(egoistPeer, true)
	disp.Drain()
	d, ok := findDlg(egoistPeer)
	if !ok || !d.IsArchived() {
		t.Fatalf("expected Egoist to be archived, got ok=%v dlg=%+v", ok, d)
	}
	if filters[0].Matches(d) {
		t.Fatalf("archived dialog must not match '所有聊天'")
	}

	mgr.SetDialogArchived(egoistPeer, false)
	disp.Drain()
	d, ok = findDlg(egoistPeer)
	if !ok || d.IsArchived() {
		t.Fatalf("expected Egoist to be unarchived, got ok=%v dlg=%+v", ok, d)
	}

	// 2. Pin, Mute, Mark Read / Unread.
	mgr.ToggleDialogPin(egoistPeer)
	disp.Drain()
	if d, _ := findDlg(egoistPeer); !d.IsPinned {
		t.Fatalf("expected Egoist to be pinned")
	}

	mgr.ToggleDialogMute(egoistPeer)
	disp.Drain()
	if d, _ := findDlg(egoistPeer); !d.IsMuted {
		t.Fatalf("expected Egoist to be muted")
	}

	// Egoist starts unread -> ToggleDialogUnread marks read, second call marks manually unread.
	mgr.ToggleDialogUnread(egoistPeer)
	disp.Drain()
	if d, _ := findDlg(egoistPeer); d.IsUnread() {
		t.Fatalf("expected Egoist to be marked read, got unread=%d mark=%v", d.UnreadCount, d.UnreadMark)
	}
	mgr.ToggleDialogUnread(egoistPeer)
	disp.Drain()
	if d, _ := findDlg(egoistPeer); !d.UnreadMark || !d.IsUnread() {
		t.Fatalf("expected Egoist to have UnreadMark=true, got %+v", d)
	}

	// 3. Clear history & Delete dialog.
	mgr.SelectPeer(savedPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ActivePeer.Peek() == savedPeer && len(mgr.State.Messages.Peek()) > 0
	}, "savedPeer history loaded")

	mgr.ClearDialogHistory(savedPeer)
	disp.Drain()
	if len(mgr.State.Messages.Peek()) != 0 {
		t.Fatalf("expected savedPeer messages cleared, got %d", len(mgr.State.Messages.Peek()))
	}

	mgr.DeleteOrLeaveDialog(savedPeer)
	disp.Drain()
	if _, stillExists := findDlg(savedPeer); stillExists {
		t.Fatalf("expected savedPeer removed after DeleteOrLeaveDialog")
	}
	if mgr.State.ActivePeer.Peek() == savedPeer {
		t.Fatalf("expected ActivePeer to advance away from deleted savedPeer")
	}
}

type staleCallbackBackend struct {
	backend.Backend
	mu           sync.Mutex
	onEvent      func(domain.Event)
	serverMsg    domain.Message
	callbackHits []string
}

func (b *staleCallbackBackend) Connect(ctx context.Context, onEvent func(domain.Event)) error {
	b.mu.Lock()
	b.onEvent = onEvent
	b.mu.Unlock()
	return b.Backend.Connect(ctx, onEvent)
}

func (b *staleCallbackBackend) PressInlineCallback(_ context.Context, _ domain.PeerKey, msgID int64, data []byte, _ bool) (*domain.BotCallbackResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := string(data)
	b.callbackHits = append(b.callbackHits, key)
	if b.serverMsg.ID == msgID && b.serverMsg.ReplyMarkup != nil {
		for _, row := range b.serverMsg.ReplyMarkup.Rows {
			for _, btn := range row {
				if btn.Kind == domain.BtnCallback && string(btn.CallbackData) == key {
					return &domain.BotCallbackResult{Message: "回调成功: " + key}, nil
				}
			}
		}
	}
	return nil, errors.New("rpcDoRequest: rpc error code 400: DATA_INVALID")
}

func (b *staleCallbackBackend) GetMessage(_ context.Context, _ domain.PeerKey, msgID int64) (*domain.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.serverMsg.ID == msgID {
		cp := b.serverMsg
		return &cp, nil
	}
	return nil, nil
}

func TestBotEditedInlineKeyboardAndDataInvalidRecovery(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()

	botPeer := domain.PeerKey{Type: domain.PeerUser, ID: 2005}
	baseFactory := mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false))
	var active *staleCallbackBackend
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		sb := &staleCallbackBackend{Backend: base}
		if cfg.Account.ID == "acc_work" {
			active = sb
		}
		return sb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return len(mgr.State.Dialogs.Peek()) > 0
	}, "work account dialogs synced")

	mgr.SelectPeer(botPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.ActivePeer.Peek() == botPeer && len(mgr.State.Messages.Peek()) >= 2
	}, "bot messages loaded")

	// 1. Verify EventMessageEdited updates ReplyMarkup immediately (not just Text/Entities).
	editedMsg := domain.Message{
		ID:       501,
		Peer:     botPeer,
		Text:     "菜单已翻到第 2 页",
		EditDate: time.Now(),
		ReplyMarkup: &domain.ReplyMarkup{
			Kind: domain.MarkupInline,
			Rows: []domain.KeyboardRow{
				{
					{Text: "📊 查询节点状态", Kind: domain.BtnCallback, CallbackData: []byte("status_v2")},
				},
			},
		},
	}
	active.mu.Lock()
	active.serverMsg = editedMsg
	emit := active.onEvent
	active.mu.Unlock()

	emit(domain.Event{
		AccountID: "acc_work",
		Kind:      domain.EventMessageEdited,
		Peer:      botPeer,
		Message:   &editedMsg,
	})
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 501 && m.ReplyMarkup != nil && len(m.ReplyMarkup.Rows) == 1 &&
				string(m.ReplyMarkup.Rows[0][0].CallbackData) == "status_v2" {
				return true
			}
		}
		return false
	}, "EventMessageEdited updated inline ReplyMarkup to status_v2")

	// 2. Simulate clicking a stale cached button (status_v1) while server has status_v2 for the same button:
	// PressInlineButton must catch 400 DATA_INVALID, refresh via GetMessage, and retry once with status_v2.
	staleMsg := editedMsg
	staleMsg.ReplyMarkup = &domain.ReplyMarkup{
		Kind: domain.MarkupInline,
		Rows: []domain.KeyboardRow{
			{
				{Text: "📊 查询节点状态", Kind: domain.BtnCallback, CallbackData: []byte("status_v1")},
			},
		},
	}
	mgr.PressInlineButton(staleMsg, staleMsg.ReplyMarkup.Rows[0][0], nil, nil)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.BotNotice.Peek() == "回调成功: status_v2"
	}, "stale DATA_INVALID button auto-refreshed and succeeded with fresh status_v2")

	// 3. Simulate server replacing/removing that button completely -> DATA_INVALID must refresh UI buttons
	// and show a friendly Chinese notice rather than raw RPC error.
	replacedMsg := editedMsg
	replacedMsg.Text = "菜单已关闭"
	replacedMsg.ReplyMarkup = nil
	active.mu.Lock()
	active.serverMsg = replacedMsg
	active.mu.Unlock()

	mgr.PressInlineButton(staleMsg, staleMsg.ReplyMarkup.Rows[0][0], nil, nil)
	waitUntil(t, disp, 2*time.Second, func() bool {
		if !strings.Contains(mgr.State.BotNotice.Peek(), "已自动刷新") {
			return false
		}
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 501 && m.ReplyMarkup == nil && m.Text == "菜单已关闭" {
				return true
			}
		}
		return false
	}, "removed button refreshed message to nil ReplyMarkup with friendly Chinese notice")
}

func TestJoinPublicGroupChannelAndApprovalFlow(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(0), mock.WithAutoReply(false)),
		Dispatcher:      disp,
		DisconnectGrace: 0,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()
	mgr.Start()

	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.Connection.Peek() == domain.ConnConnected && len(mgr.State.Dialogs.Peek()) > 0
	}, "initial account connected")

	// 1. Open a new public supergroup via t.me/go_native_ui -> starts as unjoined preview.
	if !mgr.OpenTGLink("t.me/go_native_ui") {
		t.Fatalf("expected OpenTGLink to handle t.me/go_native_ui")
	}
	var groupPeer domain.PeerKey
	waitUntil(t, disp, 2*time.Second, func() bool {
		active := mgr.State.ActivePeer.Peek()
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == active && d.Username == "go_native_ui" && d.NotJoined && d.IsGroup() && d.CanJoin() {
				groupPeer = d.Peer
				return true
			}
		}
		return false
	}, "resolved unjoined public supergroup t.me/go_native_ui")

	// 2. Join via JoinActivePeer -> NotJoined clears, member count increments, welcome message loads, and SendDraft works.
	mgr.JoinActivePeer()
	waitUntil(t, disp, 2*time.Second, func() bool {
		if mgr.State.JoiningPeer.Peek() {
			return false
		}
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == groupPeer && !d.NotJoined && d.MemberCount >= 129 {
				return strings.Contains(mgr.State.BotNotice.Peek(), "已加入")
			}
		}
		return false
	}, "joined public supergroup via JoinActivePeer")

	mgr.State.Draft.Set("大家好，刚加入群组！")
	mgr.SendDraft()
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.Text == "大家好，刚加入群组！" && m.Status == domain.StatusSent {
				return true
			}
		}
		return false
	}, "message sent successfully after joining group")

	// 3. Open an approval-required group -> JoinActivePeer sets JoinRequestSent=true without clearing NotJoined.
	if !mgr.OpenTGLink("t.me/go_approval_group") {
		t.Fatalf("expected OpenTGLink to handle t.me/go_approval_group")
	}
	var approvalPeer domain.PeerKey
	waitUntil(t, disp, 2*time.Second, func() bool {
		active := mgr.State.ActivePeer.Peek()
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == active && d.Username == "go_approval_group" && d.NotJoined && d.JoinRequest {
				approvalPeer = d.Peer
				return true
			}
		}
		return false
	}, "resolved approval-required group")

	mgr.JoinActivePeer()
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == approvalPeer && d.NotJoined && d.JoinRequestSent {
				return strings.Contains(mgr.State.BotNotice.Peek(), "等待管理员审批")
			}
		}
		return false
	}, "submitted join request for approval-required group")

	// 4. Closing an unjoined preview removes it cleanly without surfacing a leave-channel error banner.
	mgr.DeleteOrLeaveDialog(approvalPeer)
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == approvalPeer {
				return false
			}
		}
		return mgr.State.StatusBanner.Peek() == ""
	}, "closed unjoined preview cleanly")

	// 5. Open a public broadcast channel -> JoinActionLabel is '加入频道' and joining succeeds.
	if !mgr.OpenTGLink("t.me/go_news_channel") {
		t.Fatalf("expected OpenTGLink to handle t.me/go_news_channel")
	}
	var chPeer domain.PeerKey
	waitUntil(t, disp, 2*time.Second, func() bool {
		active := mgr.State.ActivePeer.Peek()
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == active && d.Username == "go_news_channel" && d.NotJoined && d.IsChannel() && d.JoinActionLabel() == "加入频道" {
				chPeer = d.Peer
				return true
			}
		}
		return false
	}, "resolved unjoined public broadcast channel")

	mgr.JoinActivePeer()
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, d := range mgr.State.Dialogs.Peek() {
			if d.Peer == chPeer && !d.NotJoined {
				return true
			}
		}
		return false
	}, "joined public broadcast channel")
}
