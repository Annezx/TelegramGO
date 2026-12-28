package tgview_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

type uiFileRefTestBackend struct {
	backend.Backend
	targetPeer    domain.PeerKey
	initialMsgs   []domain.Message
	freshByID     map[int64]domain.Message
	payloads      map[string][]byte
	thumbPayloads map[string][]byte
	requiredRef   []byte
}

func (b *uiFileRefTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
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
		return out, nil
	}
	return b.Backend.LoadHistory(ctx, peer, offsetID, limit)
}

func (b *uiFileRefTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *uiFileRefTestBackend) GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	if peer == b.targetPeer {
		if fresh, ok := b.freshByID[msgID]; ok {
			cp := fresh
			if fresh.Media != nil {
				mc := *fresh.Media
				mc.FileReference = append([]byte(nil), fresh.Media.FileReference...)
				cp.Media = &mc
			}
			return &cp, nil
		}
		return nil, nil
	}
	return b.Backend.GetMessage(ctx, peer, msgID)
}

func (b *uiFileRefTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if raw, ok := b.payloads[media.FileKey]; ok {
		if !bytes.Equal(media.FileReference, b.requiredRef) {
			return "", errors.New("get file: get next chunk: invoke pool: rpcDoRequest: rpc error code 400: FILE_REFERENCE_EXPIRED")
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

func (b *uiFileRefTestBackend) DownloadThumbnail(ctx context.Context, media domain.MediaAttachment, destPath string) (string, error) {
	if raw, ok := b.thumbPayloads[media.ThumbFileKey]; ok {
		if !bytes.Equal(media.FileReference, b.requiredRef) {
			return "", errors.New("get file: get next chunk: invoke pool: rpcDoRequest: rpc error code 400: FILE_REFERENCE_EXPIRED")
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

func TestUIPhotoAndVideoPreviewRecoverFromFileReferenceExpired(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()
	expiredRef := []byte("ui_expired_ref")
	freshRef := []byte("ui_fresh_ref")

	photoRaw := makeUIPNG(t, 42, 171, 238)
	thumbRaw := makeUIPNG(t, 52, 199, 89)
	videoRaw := makeUIWebM(t)

	photoMsg := domain.Message{
		ID:         9101,
		Peer:       peer,
		SenderName: "Maya",
		Date:       now.Add(-2 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileKey:       "ui_exp_photo",
			FileID:        910101,
			AccessHash:    101,
			FileReference: expiredRef,
			ThumbSize:     "y",
			FileName:      "recovered_photo.png",
			MimeType:      "image/png",
			SizeBytes:     int64(len(photoRaw)),
			Width:         80,
			Height:        60,
		},
	}
	videoMsg := domain.Message{
		ID:         9102,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       now.Add(-time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaVideo,
			IsDocument:    true,
			FileKey:       "ui_exp_video",
			FileID:        910202,
			AccessHash:    202,
			FileReference: expiredRef,
			ThumbSize:     "m",
			ThumbFileKey:  "ui_exp_video_thumb",
			FileName:      "recovered_clip.webm",
			MimeType:      "video/webm",
			SizeBytes:     int64(len(videoRaw)),
			Width:         64,
			Height:        64,
			Duration:      2,
		},
	}
	freshCopy := func(m domain.Message) domain.Message {
		cp := m
		mc := *m.Media
		mc.FileReference = freshRef
		cp.Media = &mc
		return cp
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &uiFileRefTestBackend{
			Backend:     base,
			targetPeer:  peer,
			initialMsgs: []domain.Message{photoMsg, videoMsg},
			freshByID: map[int64]domain.Message{
				photoMsg.ID: freshCopy(photoMsg),
				videoMsg.ID: freshCopy(videoMsg),
			},
			payloads: map[string][]byte{
				photoMsg.Media.FileKey: photoRaw,
				videoMsg.Media.FileKey: videoRaw,
			},
			thumbPayloads: map[string][]byte{
				videoMsg.Media.ThumbFileKey: thumbRaw,
			},
			requiredRef: freshRef,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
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

	// Photo inline preview and video preview card must auto-recover with zero FILE_REFERENCE_EXPIRED errors.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasPhoto := tester.Find("预览图片 recovered_photo.png")
		_, hasVideo := tester.Find("预览视频 recovered_clip.webm")
		if hasPhoto && hasVideo {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, ok := tester.Find("预览图片 recovered_photo.png"); !ok {
		t.Fatalf("expected inline photo preview after FILE_REFERENCE_EXPIRED recovery")
	}
	if _, ok := tester.Find("预览视频 recovered_clip.webm"); !ok {
		t.Fatalf("expected video preview card '预览视频 recovered_clip.webm'")
	}

	// Open video Lightbox -> must auto-refresh FileReference and play cleanly without any error banner.
	if err := tester.Click("预览视频 recovered_clip.webm"); err != nil {
		t.Fatalf("click video preview: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("播放暂停视频"); ok && mgr.State.LightboxError.Peek() == "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, ok := tester.Find("播放暂停视频"); !ok {
		t.Fatalf("expected video player controls in Lightbox after FILE_REFERENCE_EXPIRED recovery (lightboxErr=%q)", mgr.State.LightboxError.Peek())
	}
	if errText := mgr.State.LightboxError.Peek(); errText != "" {
		t.Fatalf("unexpected LightboxError after recovery: %q", errText)
	}
	if err := tester.Click("关闭视频预览"); err != nil {
		t.Fatalf("close video lightbox: %v", err)
	}
	tester.Frame()

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
