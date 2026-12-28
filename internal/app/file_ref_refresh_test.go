package app_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/audiox"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const rawFileRefExpiredErr = "get file: get next chunk: invoke pool: rpcDoRequest: rpc error code 400: FILE_REFERENCE_EXPIRED"

type fileRefExpiryTestBackend struct {
	backend.Backend

	mu             sync.Mutex
	targetPeer     domain.PeerKey
	initialMsgs    []domain.Message
	freshMsgsByID  map[int64]domain.Message
	payloads       map[string][]byte
	thumbPayloads  map[string][]byte
	requiredRef    []byte
	getMsgCalls    atomic.Int32
	expiredRejects atomic.Int32
}

func (b *fileRefExpiryTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
		b.mu.Lock()
		out := make([]domain.Message, len(b.initialMsgs))
		for i, m := range b.initialMsgs {
			cp := m
			if m.Media != nil {
				mc := *m.Media
				mc.FileReference = append([]byte(nil), m.Media.FileReference...)
				cp.Media = &mc
			}
			out[i] = cp
		}
		b.mu.Unlock()
		return out, nil
	}
	return b.Backend.LoadHistory(ctx, peer, offsetID, limit)
}

func (b *fileRefExpiryTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *fileRefExpiryTestBackend) GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	if peer == b.targetPeer {
		b.getMsgCalls.Add(1)
		b.mu.Lock()
		fresh, ok := b.freshMsgsByID[msgID]
		b.mu.Unlock()
		if !ok {
			return nil, nil
		}
		cp := fresh
		if fresh.Media != nil {
			mc := *fresh.Media
			mc.FileReference = append([]byte(nil), fresh.Media.FileReference...)
			cp.Media = &mc
		}
		return &cp, nil
	}
	return b.Backend.GetMessage(ctx, peer, msgID)
}

func (b *fileRefExpiryTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if raw, ok := b.payloads[media.FileKey]; ok {
		if !bytes.Equal(media.FileReference, b.requiredRef) {
			b.expiredRejects.Add(1)
			return "", errors.New(rawFileRefExpiredErr)
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(destPath, raw, 0o600); err != nil {
			return "", err
		}
		if onProgress != nil {
			onProgress(1)
		}
		return destPath, nil
	}
	return b.Backend.DownloadMedia(ctx, media, destPath, onProgress)
}

func (b *fileRefExpiryTestBackend) DownloadThumbnail(ctx context.Context, media domain.MediaAttachment, destPath string) (string, error) {
	if raw, ok := b.thumbPayloads[media.ThumbFileKey]; ok {
		if !bytes.Equal(media.FileReference, b.requiredRef) {
			b.expiredRejects.Add(1)
			return "", errors.New(rawFileRefExpiredErr)
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(destPath, raw, 0o600); err != nil {
			return "", err
		}
		return destPath, nil
	}
	return b.Backend.DownloadThumbnail(ctx, media, destPath)
}

func makeSampleOggVoiceBytes(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "demo.ogg")
	if _, _, err := audiox.SynthesizeDemoVoiceOgg(path); err != nil {
		t.Fatalf("SynthesizeDemoVoiceOgg: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile demo.ogg: %v", err)
	}
	return raw
}

func TestFileReferenceExpiredAutoRefreshesPhotoVideoThumbDownloadsAndVoice(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	downloadsDir := t.TempDir()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()

	expiredRef := []byte("expired_file_ref_v1")
	freshRef := []byte("fresh_file_ref_v2")

	photoRaw := makeSamplePNGBytes(t, 42, 171, 238)
	thumbRaw := makeSamplePNGBytes(t, 16, 185, 129)
	videoRaw := makeSampleWebMBytes(t, false)
	docRaw := []byte("Refreshed TelegramGO report PDF")
	voiceRaw := makeSampleOggVoiceBytes(t)

	photoMsg := domain.Message{
		ID:         8101,
		Peer:       peer,
		SenderName: "Maya",
		Date:       now.Add(-5 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileKey:       "exp_photo_8101",
			FileID:        810101,
			AccessHash:    111,
			FileReference: expiredRef,
			ThumbSize:     "y",
			FileName:      "sunset.png",
			MimeType:      "image/png",
			SizeBytes:     int64(len(photoRaw)),
			Width:         48,
			Height:        36,
		},
	}
	videoMsg := domain.Message{
		ID:         8102,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       now.Add(-4 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaVideo,
			IsDocument:    true,
			FileKey:       "exp_video_8102",
			FileID:        810202,
			AccessHash:    222,
			FileReference: expiredRef,
			ThumbSize:     "m",
			ThumbFileKey:  "exp_video_thumb_8102",
			FileName:      "clip.webm",
			MimeType:      "video/webm",
			SizeBytes:     int64(len(videoRaw)),
			Width:         64,
			Height:        64,
			Duration:      2,
		},
	}
	docMsg := domain.Message{
		ID:         8103,
		Peer:       peer,
		SenderName: "Maya",
		Date:       now.Add(-3 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaDocument,
			IsDocument:    true,
			FileKey:       "exp_doc_8103",
			FileID:        810303,
			AccessHash:    333,
			FileReference: expiredRef,
			FileName:      "quarterly_report.pdf",
			MimeType:      "application/pdf",
			SizeBytes:     int64(len(docRaw)),
		},
	}
	voiceMsg := domain.Message{
		ID:         8104,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       now.Add(-2 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaVoice,
			IsDocument:    true,
			FileKey:       "exp_voice_8104",
			FileID:        810404,
			AccessHash:    444,
			FileReference: expiredRef,
			FileName:      "voice_note.ogg",
			MimeType:      "audio/ogg",
			SizeBytes:     int64(len(voiceRaw)),
			Duration:      1,
		},
	}

	withFreshRef := func(m domain.Message) domain.Message {
		cp := m
		mc := *m.Media
		mc.FileReference = freshRef
		cp.Media = &mc
		return cp
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	var (
		mu sync.Mutex
		tb *fileRefExpiryTestBackend
	)
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		inst := &fileRefExpiryTestBackend{
			Backend:     base,
			targetPeer:  peer,
			initialMsgs: []domain.Message{photoMsg, videoMsg, docMsg, voiceMsg},
			freshMsgsByID: map[int64]domain.Message{
				photoMsg.ID: withFreshRef(photoMsg),
				videoMsg.ID: withFreshRef(videoMsg),
				docMsg.ID:   withFreshRef(docMsg),
				voiceMsg.ID: withFreshRef(voiceMsg),
			},
			payloads: map[string][]byte{
				photoMsg.Media.FileKey: photoRaw,
				videoMsg.Media.FileKey: videoRaw,
				docMsg.Media.FileKey:   docRaw,
				voiceMsg.Media.FileKey: voiceRaw,
			},
			thumbPayloads: map[string][]byte{
				videoMsg.Media.ThumbFileKey: thumbRaw,
			},
			requiredRef: freshRef,
		}
		mu.Lock()
		tb = inst
		mu.Unlock()
		return inst, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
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

	// 1. Photo inline auto-preview AND video poster thumbnail must both recover from FILE_REFERENCE_EXPIRED automatically!
	waitUntil(t, disp, 4*time.Second, func() bool {
		var photoOK, thumbOK bool
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == photoMsg.ID && m.Media != nil && m.Media.LocalPath != "" && m.Media.Error == "" {
				if bytes.Equal(m.Media.FileReference, freshRef) {
					photoOK = true
				}
			}
			if m.ID == videoMsg.ID && m.Media != nil && m.Media.ThumbLocalPath != "" && m.Media.Error == "" {
				if bytes.Equal(m.Media.FileReference, freshRef) {
					thumbOK = true
				}
			}
		}
		return photoOK && thumbOK
	}, "photo auto-preview and video thumbnail auto-recovered from FILE_REFERENCE_EXPIRED")

	// 2. Open video Lightbox passing the STALE videoMsg (still holding expiredRef!) -> must succeed cleanly!
	mgr.OpenMediaLightbox(videoMsg)
	waitUntil(t, disp, 4*time.Second, func() bool {
		return mgr.State.LightboxOpen.Peek() &&
			!mgr.State.LightboxDownloading.Peek() &&
			mgr.State.LightboxError.Peek() == "" &&
			mgr.State.LightboxPath.Peek() != ""
	}, "video lightbox downloaded cleanly after FileReference refresh")
	if _, err := os.Stat(mgr.State.LightboxPath.Peek()); err != nil {
		t.Fatalf("expected downloaded video file at %s: %v", mgr.State.LightboxPath.Peek(), err)
	}

	// 3. Download document to real Downloads folder using stale docMsg -> must auto-refresh and save into downloadsDir!
	mgr.DownloadFileToDownloads(docMsg)
	wantDocPath := filepath.Join(downloadsDir, "quarterly_report.pdf")
	waitUntil(t, disp, 4*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == docMsg.ID && m.Media != nil && m.Media.SavedPath == wantDocPath && m.Media.Error == "" {
				return true
			}
		}
		return false
	}, "document downloaded to DownloadsDir after FILE_REFERENCE_EXPIRED refresh")
	if got, err := os.ReadFile(wantDocPath); err != nil || !bytes.Equal(got, docRaw) {
		t.Fatalf("downloaded document content mismatch: err=%v len=%d", err, len(got))
	}

	// 4. Play voice message using stale voiceMsg -> must auto-refresh and download .ogg cleanly!
	mgr.TogglePlayVoice(voiceMsg)
	waitUntil(t, disp, 4*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == voiceMsg.ID && m.Media != nil && m.Media.LocalPath != "" && m.Media.Error == "" {
				return true
			}
		}
		return false
	}, "voice message downloaded cleanly after FILE_REFERENCE_EXPIRED refresh")

	mu.Lock()
	rejects := tb.expiredRejects.Load()
	refreshes := tb.getMsgCalls.Load()
	mu.Unlock()
	if rejects == 0 || refreshes == 0 {
		t.Fatalf("expected FILE_REFERENCE_EXPIRED rejections and GetMessage refreshes to occur, got rejects=%d refreshes=%d", rejects, refreshes)
	}
}

func TestFileReferenceExpiredDeletedMessageShowsFriendlyError(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	expiredRef := []byte("expired_deleted_ref")

	deletedPhoto := domain.Message{
		ID:         8201,
		Peer:       peer,
		SenderName: "Maya",
		Date:       time.Now().Add(-time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileKey:       "exp_deleted_8201",
			FileID:        820101,
			AccessHash:    555,
			FileReference: expiredRef,
			ThumbSize:     "y",
			FileName:      "gone.png",
			MimeType:      "image/png",
			SizeBytes:     100,
			Width:         48,
			Height:        36,
		},
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &fileRefExpiryTestBackend{
			Backend:       base,
			targetPeer:    peer,
			initialMsgs:   []domain.Message{deletedPhoto},
			freshMsgsByID: map[int64]domain.Message{}, // Server returns nil (message deleted)
			payloads:      map[string][]byte{deletedPhoto.Media.FileKey: makeSamplePNGBytes(t, 1, 2, 3)},
			thumbPayloads: map[string][]byte{},
			requiredRef:   []byte("never_matching_ref"),
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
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

	waitUntil(t, disp, 4*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == deletedPhoto.ID && m.Media != nil && m.Media.Error != "" {
				return true
			}
		}
		return false
	}, "deleted message error surfaced cleanly")

	var gotErr string
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == deletedPhoto.ID && m.Media != nil {
			gotErr = m.Media.Error
		}
	}
	if !strings.Contains(gotErr, "文件引用已过期且无法刷新") || strings.Contains(gotErr, "rpcDoRequest") {
		t.Fatalf("expected friendly Chinese FileReference error, got %q", gotErr)
	}
}
