package app

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const mediaCacheMaxBytes = 256 << 20 // 256 MiB disk LRU cap per account

// LoadBitmap returns a scaled *ui.Bitmap from the shared bounded LRU cache.
func (m *AccountManager) LoadBitmap(path string, maxSide int) (*ui.Bitmap, error) {
	if m.bitmaps == nil {
		return nil, os.ErrNotExist
	}
	return m.bitmaps.Load(path, maxSide)
}

// LoadBitmapAsync returns a cached *ui.Bitmap immediately without blocking the UI thread.
// On a cache miss it schedules deduplicated background decoding and bumps State.BitmapVersion once ready.
func (m *AccountManager) LoadBitmapAsync(path string, maxSide int) *ui.Bitmap {
	if path == "" || m.bitmaps == nil {
		return nil
	}
	if bmp, ok := m.bitmaps.Peek(path, maxSide); ok {
		return bmp
	}
	key := fmt.Sprintf("%s#%d", path, maxSide)
	m.bitmapMu.Lock()
	if m.bitmapInFlight[key] {
		m.bitmapMu.Unlock()
		return nil
	}
	m.bitmapInFlight[key] = true
	m.bitmapMu.Unlock()

	m.goRun(func() {
		defer func() {
			m.bitmapMu.Lock()
			delete(m.bitmapInFlight, key)
			m.bitmapMu.Unlock()
		}()

		select {
		case m.bitmapSem <- struct{}{}:
			defer func() { <-m.bitmapSem }()
		case <-m.rootCtx.Done():
			return
		}

		if bmp, err := m.bitmaps.Load(path, maxSide); err == nil && bmp != nil {
			m.notifyBitmapReady()
		}
	})
	return nil
}

func (m *AccountManager) notifyBitmapReady() {
	if !m.bitmapNotifyPending.CompareAndSwap(false, true) {
		return
	}
	m.post(func() {
		m.bitmapNotifyPending.Store(false)
		m.State.BitmapVersion.Update(func(v uint64) uint64 { return v + 1 })
	})
}

// prewarmMessageBitmaps decodes cached bitmaps for the newest visible messages in the background
// so switching chats immediately populates photos, thumbnails, and member avatars without UI-thread jank.
func (m *AccountManager) prewarmMessageBitmaps(msgs []domain.Message) {
	if m.bitmaps == nil || len(msgs) == 0 {
		return
	}
	start := len(msgs) - 16
	if start < 0 {
		start = 0
	}
	for i := len(msgs) - 1; i >= start; i-- {
		msg := msgs[i]
		if !msg.Outgoing {
			avPath := m.ResolveAvatarPath(msg.SenderAvatarFileKey, msg.SenderAvatarLocalPath)
			if avPath != "" {
				m.LoadBitmapAsync(avPath, 64)
			}
		}
		if msg.Media == nil {
			continue
		}
		if msg.Media.LocalPath != "" {
			switch {
			case msg.Media.Kind == domain.MediaPhoto || msg.Media.IsPreviewableImage():
				m.LoadBitmapAsync(msg.Media.LocalPath, 480)
			case msg.Media.Kind == domain.MediaSticker && !msg.Media.IsTGS():
				m.LoadBitmapAsync(msg.Media.LocalPath, 384)
			}
		}
		if msg.Media.ThumbLocalPath != "" {
			m.LoadBitmapAsync(msg.Media.ThumbLocalPath, 480)
		}
	}
}

// StartEdit enters message edit mode in the composer for an outgoing message.
func (m *AccountManager) StartEdit(msg domain.Message) {
	if !msg.Outgoing || msg.ID <= 0 {
		return
	}
	preview := msg.Text
	if len([]rune(preview)) > 60 {
		preview = string([]rune(preview)[:60]) + "…"
	}
	m.post(func() {
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		m.State.PendingFilePath.Set("")
		m.State.PendingFileName.Set("")
		m.State.PendingFileIsImg.Set(false)
		m.State.PendingFileIsVideo.Set(false)
		m.State.PendingFileThumb.Set("")
		m.State.EditingMsgID.Set(msg.ID)
		m.State.EditingPreview.Set(preview)
		m.State.Draft.Set(msg.Text)
	})
}

// CancelEdit exits message edit mode and clears the draft.
func (m *AccountManager) CancelEdit() {
	m.post(func() {
		m.State.EditingMsgID.Set(0)
		m.State.EditingPreview.Set("")
		m.State.Draft.Set("")
	})
}

func (m *AccountManager) commitEdit(peer domain.PeerKey, msgID int64, newText string) {
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	now := time.Now()
	msgs := rt.Cache.Messages(peer)
	for i := range msgs {
		if msgs[i].ID == msgID {
			msgs[i].Text = newText
			msgs[i].EditDate = now
			break
		}
	}
	_ = rt.Cache.SaveMessages(peer, msgs)
	dialogs := m.syncDialogTopLocked(rt, peer, msgs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.EditingMsgID.Set(0)
		m.State.EditingPreview.Set("")
		m.State.Draft.Set("")
		m.State.Messages.Set(msgs)
		if dialogs != nil {
			m.State.Dialogs.Set(dialogs)
		}
	})

	if b == nil {
		return
	}
	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		edited, err := b.EditMessage(ctx, peer, msgID, newText)
		if err != nil || edited == nil {
			return
		}
		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		cur := rt.Cache.Messages(peer)
		for i := range cur {
			if cur[i].ID == msgID {
				cur[i].Text = edited.Text
				if !edited.EditDate.IsZero() {
					cur[i].EditDate = edited.EditDate
				}
				break
			}
		}
		_ = rt.Cache.SaveMessages(peer, cur)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				if m.State.ActivePeer.Peek() == peer {
					m.State.Messages.Set(cur)
				}
			})
		}
	})
}

// DeleteMessage optimistically removes a message locally and deletes it remotely via MTProto.
func (m *AccountManager) DeleteMessage(msg domain.Message) {
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	msgs := rt.Cache.Messages(peer)
	kept := make([]domain.Message, 0, len(msgs))
	for _, item := range msgs {
		if (msg.ID > 0 && item.ID == msg.ID) || (msg.LocalID != 0 && item.LocalID == msg.LocalID) {
			continue
		}
		kept = append(kept, item)
	}
	_ = rt.Cache.SaveMessages(peer, kept)
	dialogs := m.syncDialogTopLocked(rt, peer, kept)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		if m.State.EditingMsgID.Peek() == msg.ID {
			m.State.EditingMsgID.Set(0)
			m.State.EditingPreview.Set("")
			m.State.Draft.Set("")
		}
		if m.State.ActivePeer.Peek() == peer {
			m.State.Messages.Set(kept)
		}
		if dialogs != nil {
			m.State.Dialogs.Set(dialogs)
		}
	})

	if b != nil && msg.ID > 0 {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			_ = b.DeleteMessages(ctx, peer, []int64{msg.ID}, true)
		})
	}
}

// AttachFile stages a local file (from file picker or drag-and-drop) for sending with an optional caption.
// For images and videos, it also prepares a thumbnail preview for the composer bar.
func (m *AccountManager) AttachFile(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	stat, err := os.Stat(path)
	if err != nil || stat.IsDir() {
		return
	}
	isImg := IsStaticImagePath(path)
	isVideo := IsVideoPath(path)
	baseName := filepath.Base(path)

	m.mu.Lock()
	id := m.activeID
	var mediaDir string
	if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
		mediaDir = rt.Cache.MediaDir()
	}
	m.mu.Unlock()

	initialThumb := ""
	if isImg {
		initialThumb = path
	}

	m.post(func() {
		m.State.EditingMsgID.Set(0)
		m.State.EditingPreview.Set("")
		m.State.PendingFilePath.Set(path)
		m.State.PendingFileName.Set(baseName)
		m.State.PendingFileIsImg.Set(isImg)
		m.State.PendingFileIsVideo.Set(isVideo)
		m.State.PendingFileThumb.Set(initialThumb)
	})

	// Extract a first-frame poster PNG off the UI thread for staged video/GIF attachments.
	if isVideo && mediaDir != "" {
		outThumb := filepath.Join(mediaDir, sanitizeFileName(fmt.Sprintf("staged_thumb_%d_%s.png", stat.ModTime().UnixNano(), baseName)))
		m.goRun(func() {
			_, _, _, thumbPath, err := ExtractVideoPreview(path, outThumb)
			if err != nil || thumbPath == "" {
				return
			}
			m.post(func() {
				if m.State.PendingFilePath.Peek() == path {
					m.State.PendingFileThumb.Set(thumbPath)
				}
			})
		})
	}
}

// ClearPendingFile removes the staged attachment from the composer bar.
func (m *AccountManager) ClearPendingFile() {
	m.post(func() {
		m.State.PendingFilePath.Set("")
		m.State.PendingFileName.Set("")
		m.State.PendingFileIsImg.Set(false)
		m.State.PendingFileIsVideo.Set(false)
		m.State.PendingFileThumb.Set("")
	})
}

func (m *AccountManager) sendPendingFile(peer domain.PeerKey, filePath, caption string, replyTo int64, replyPreview string) {
	stat, err := os.Stat(filePath)
	if err != nil {
		m.ClearPendingFile()
		return
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	baseName := filepath.Base(filePath)
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	kind := domain.MediaDocument
	isDoc := true
	animated := false
	switch {
	case IsStaticImagePath(filePath):
		kind = domain.MediaPhoto
		isDoc = false
	case ext == ".gif":
		kind = domain.MediaVideo
		animated = true
	case IsVideoPath(filePath):
		kind = domain.MediaVideo
	}
	stagedThumb := m.State.PendingFileThumb.Peek()
	if kind == domain.MediaPhoto {
		stagedThumb = ""
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	localID := -m.nextLocalID.Add(1)
	randomID := time.Now().UnixNano()
	optimistic := domain.Message{
		ID:           localID,
		LocalID:      localID,
		Peer:         peer,
		SenderID:     rt.Profile.UserID,
		SenderName:   rt.Profile.DisplayName(),
		Outgoing:     true,
		Date:         time.Now(),
		ReplyToID:    replyTo,
		ReplyPreview: replyPreview,
		Text:         caption,
		Status:       domain.StatusSending,
		RandomID:     randomID,
		Media: &domain.MediaAttachment{
			Kind:           kind,
			IsDocument:     isDoc,
			Animated:       animated,
			FileKey:        fmt.Sprintf("pending_%d_%s", -localID, baseName),
			FileName:       baseName,
			MimeType:       mimeType,
			SizeBytes:      stat.Size(),
			LocalPath:      filePath,
			ThumbLocalPath: stagedThumb,
			Caption:        caption,
			Progress:       0.1,
			Downloading:    true,
		},
	}

	msgs := append(rt.Cache.Messages(peer), optimistic)
	_ = rt.Cache.SaveMessages(peer, msgs)
	_ = rt.Cache.SaveDraft(peer, "")
	dialogs := m.syncDialogTopLocked(rt, peer, msgs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.PendingFilePath.Set("")
		m.State.PendingFileName.Set("")
		m.State.PendingFileIsImg.Set(false)
		m.State.PendingFileIsVideo.Set(false)
		m.State.PendingFileThumb.Set("")
		m.State.Draft.Set("")
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		m.State.Messages.Set(msgs)
		if dialogs != nil {
			m.State.Dialogs.Set(dialogs)
		}
	})

	if b == nil {
		return
	}

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 2*time.Minute)
		defer cancel()
		sent, err := b.SendMedia(ctx, peer, filePath, caption, replyTo, randomID, func(progress float64) {
			m.updateMessageMediaProgress(id, peer, localID, progress, "", true, "")
		})
		if err != nil {
			m.updateMessageMediaProgress(id, peer, localID, 0, "", false, err.Error())
			return
		}
		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		cur := rt.Cache.Messages(peer)
		for i := range cur {
			if cur[i].LocalID == localID {
				prevThumb := ""
				if cur[i].Media != nil {
					prevThumb = cur[i].Media.ThumbLocalPath
				}
				if sent != nil {
					cur[i].ID = sent.ID
					cur[i].Date = sent.Date
					cur[i].Status = domain.StatusSent
					if sent.Media != nil {
						cur[i].Media = sent.Media
						if cur[i].Media.ThumbLocalPath == "" && prevThumb != "" {
							cur[i].Media.ThumbLocalPath = prevThumb
						}
						cur[i].Media.Progress = 1
						cur[i].Media.Downloading = false
					}
				}
				break
			}
		}
		_ = rt.Cache.SaveMessages(peer, cur)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				if m.State.ActivePeer.Peek() == peer {
					m.State.Messages.Set(cur)
				}
			})
		}
	})
}

const (
	autoPreviewMaxImageDocBytes = 10 << 20 // 10 MiB auto-preview ceiling for uncompressed image documents
	autoPreviewMaxStickerBytes  = 5 << 20  // 5 MiB ceiling for WebP/WebM stickers
	autoPreviewMaxWebMBytes     = 8 << 20  // 8 MiB auto-preview ceiling for thumbnail-less WebM clips
)

func mediaCacheExtension(media domain.MediaAttachment) string {
	if ext := strings.ToLower(filepath.Ext(media.FileName)); ext != "" {
		return ext
	}
	mimeLower := strings.ToLower(strings.TrimSpace(media.MimeType))
	switch mimeLower {
	case "image/webp":
		return ".webp"
	case "video/webm":
		return ".webm"
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "audio/ogg":
		return ".ogg"
	case "application/x-tgsticker":
		return ".tgs"
	}
	if exts, err := mime.ExtensionsByType(media.MimeType); err == nil && len(exts) > 0 {
		return exts[0]
	}
	switch media.Kind {
	case domain.MediaPhoto:
		return ".jpg"
	case domain.MediaVideo:
		return ".mp4"
	case domain.MediaVoice:
		return ".ogg"
	case domain.MediaSticker:
		if media.IsWebM() {
			return ".webm"
		}
		return ".webp"
	default:
		return ""
	}
}

func isStrippedThumbPath(path string) bool {
	return path != "" && strings.Contains(filepath.Base(path), "_stripped")
}

func needsThumbUpgrade(media domain.MediaAttachment) bool {
	if media.ThumbLocalPath == "" {
		return true
	}
	return isStrippedThumbPath(media.ThumbLocalPath) && media.ThumbSize != ""
}

func shouldAutoPreviewFull(media domain.MediaAttachment) bool {
	switch media.Kind {
	case domain.MediaPhoto:
		if !media.IsDocument {
			return true
		}
		return media.SizeBytes <= 0 || media.SizeBytes <= autoPreviewMaxImageDocBytes
	case domain.MediaSticker:
		if media.IsTGS() {
			return false
		}
		return media.SizeBytes <= 0 || media.SizeBytes <= autoPreviewMaxStickerBytes
	case domain.MediaVideo:
		if media.IsWebM() && media.ThumbSize == "" {
			return media.SizeBytes <= 0 || media.SizeBytes <= autoPreviewMaxWebMBytes
		}
		return false
	case domain.MediaDocument:
		if media.IsPreviewableImage() {
			return media.SizeBytes <= 0 || media.SizeBytes <= autoPreviewMaxImageDocBytes
		}
		if media.IsWebM() && media.ThumbSize == "" {
			return media.SizeBytes <= 0 || media.SizeBytes <= autoPreviewMaxWebMBytes
		}
		return false
	default:
		return false
	}
}

// DownloadMessageMedia downloads a message's attachment into the user's Downloads folder (wired in downloads.go).
// Preview auto-fetching and lightbox streaming use downloadMediaToCache instead.
func (m *AccountManager) DownloadMessageMedia(msg domain.Message) {
	m.DownloadFileToDownloads(msg)
}

// downloadMediaToCache fetches media into the account's isolated LRU cache folder for inline or lightbox preview.
// Concurrent requests for the same FileKey are deduplicated via mediaInFlight; background auto-prefetch jobs
// share a bounded concurrency semaphore (4 workers) and bail out early if the user switches chats/accounts.
func (m *AccountManager) downloadMediaToCache(id domain.AccountID, peer domain.PeerKey, msg domain.Message, priority bool) {
	if msg.Media == nil || peer.IsZero() {
		return
	}

	m.mu.Lock()
	if id == "" {
		id = m.activeID
	}
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return
	}

	fileKey := msg.Media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("msg_%d_%s", msg.StableKey(), msg.Media.FileName)
	}
	inFlightKey := string(id) + ":media:" + fileKey

	// Fast-path: check SQLite media LRU cache on disk first (verifying file still exists).
	if cachedPath, found := rt.Cache.LookupMedia(fileKey); found {
		delete(m.mediaFailed, inFlightKey)
		m.mu.Unlock()
		m.updateMessageMediaProgress(id, peer, msg.StableKey(), 1, cachedPath, false, "")
		if msg.Media.IsWebM() && needsThumbUpgrade(*msg.Media) {
			cp := msg
			mCopy := *msg.Media
			mCopy.LocalPath = cachedPath
			cp.Media = &mCopy
			m.downloadThumbnailToCache(id, peer, cp, false)
		}
		return
	}

	if m.mediaInFlight[inFlightKey] {
		m.mu.Unlock()
		return
	}
	if !priority && m.mediaFailed[inFlightKey] {
		m.mu.Unlock()
		return
	}
	if priority {
		delete(m.mediaFailed, inFlightKey)
	}
	m.mediaInFlight[inFlightKey] = true

	ext := mediaCacheExtension(*msg.Media)
	safeName := sanitizeFileName(fileKey + ext)
	destPath := filepath.Join(rt.Cache.MediaDir(), safeName)
	b := rt.Backend
	mediaCopy := latestCachedMediaLocatorLocked(rt, peer, msg.ID, *msg.Media)
	mediaCopy.FileKey = fileKey
	m.mu.Unlock()

	if priority {
		m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0.05, "", true, "")
	}

	m.goRun(func() {
		defer func() {
			m.mu.Lock()
			delete(m.mediaInFlight, inFlightKey)
			m.mu.Unlock()
		}()

		if !priority {
			select {
			case m.mediaPrefetchSem <- struct{}{}:
				defer func() { <-m.mediaPrefetchSem }()
			case <-m.rootCtx.Done():
				return
			}
			// Skip stale background prefetch if the user switched account or conversation while queued.
			if !m.isMediaPrefetchRelevant(id, peer) {
				return
			}
			// Re-check local cache & re-hydrate FileReference after waiting in queue (history sync may have refreshed it).
			m.mu.Lock()
			if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
				if cachedPath, found := rt.Cache.LookupMedia(fileKey); found {
					delete(m.mediaFailed, inFlightKey)
					m.mu.Unlock()
					m.updateMessageMediaProgress(id, peer, msg.StableKey(), 1, cachedPath, false, "")
					return
				}
				mediaCopy = latestCachedMediaLocatorLocked(rt, peer, msg.ID, mediaCopy)
				mediaCopy.FileKey = fileKey
			}
			m.mu.Unlock()
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0.05, "", true, "")
		}

		ctx, cancel := context.WithTimeout(m.rootCtx, 2*time.Minute)
		defer cancel()
		localPath, updatedMedia, err := m.downloadMediaWithFileRefRefresh(ctx, id, peer, b, msg, mediaCopy, destPath, func(p float64) {
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), p, "", true, "")
		})
		mediaCopy = updatedMedia
		if err != nil {
			m.mu.Lock()
			m.mediaFailed[inFlightKey] = true
			m.mu.Unlock()
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0, "", false, formatMediaDownloadError(err))
			return
		}

		var sizeBytes int64
		if stat, serr := os.Stat(localPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		delete(m.mediaFailed, inFlightKey)
		if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
			_ = rt.Cache.PutMedia(fileKey, localPath, mediaCopy.MimeType, sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		m.mu.Unlock()

		m.updateMessageMediaProgress(id, peer, msg.StableKey(), 1, localPath, false, "")

		// For WebM videos/stickers or videos without a sharp poster, extract a local PNG poster immediately.
		if (mediaCopy.IsWebM() || mediaCopy.Kind == domain.MediaVideo) && needsThumbUpgrade(mediaCopy) {
			cp := msg
			mCopy := mediaCopy
			mCopy.LocalPath = localPath
			cp.Media = &mCopy
			m.downloadThumbnailToCache(id, peer, cp, false)
		}
	})
}

func (m *AccountManager) isMediaPrefetchRelevant(id domain.AccountID, peer domain.PeerKey) bool {
	m.mu.Lock()
	sameAccount := m.activeID == id
	m.mu.Unlock()
	if !sameAccount {
		return false
	}
	m.historyMu.Lock()
	curPeer := m.activePeer
	m.historyMu.Unlock()
	return curPeer == peer || curPeer.IsZero()
}

// DownloadMessageThumbnail downloads or extracts a lightweight preview poster frame for a video/sticker/document message.
func (m *AccountManager) DownloadMessageThumbnail(msg domain.Message) {
	if msg.Media == nil {
		return
	}
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}
	if peer.IsZero() {
		return
	}
	m.mu.Lock()
	id := m.activeID
	m.mu.Unlock()
	m.downloadThumbnailToCache(id, peer, msg, false)
}

func (m *AccountManager) downloadThumbnailToCache(id domain.AccountID, peer domain.PeerKey, msg domain.Message, priority bool) {
	if msg.Media == nil || !needsThumbUpgrade(*msg.Media) || peer.IsZero() {
		return
	}

	m.mu.Lock()
	if id == "" {
		id = m.activeID
	}
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return
	}
	thumbKey := msg.Media.ThumbFileKey
	if thumbKey == "" {
		thumbKey = fmt.Sprintf("thumb_%d", msg.StableKey())
	}
	inFlightKey := string(id) + ":thumb:" + thumbKey

	if cachedThumb, found := rt.Cache.LookupMedia(thumbKey); found {
		delete(m.mediaFailed, inFlightKey)
		m.mu.Unlock()
		m.updateMessageThumbPath(id, peer, msg.StableKey(), cachedThumb, 0, 0, 0)
		return
	}
	if m.mediaInFlight[inFlightKey] {
		m.mu.Unlock()
		return
	}
	if !priority && m.mediaFailed[inFlightKey] {
		m.mu.Unlock()
		return
	}
	m.mediaInFlight[inFlightKey] = true

	destPath := filepath.Join(rt.Cache.MediaDir(), sanitizeFileName(thumbKey+".png"))
	b := rt.Backend
	mediaCopy := latestCachedMediaLocatorLocked(rt, peer, msg.ID, *msg.Media)
	mediaCopy.ThumbFileKey = thumbKey
	m.mu.Unlock()

	m.goRun(func() {
		defer func() {
			m.mu.Lock()
			delete(m.mediaInFlight, inFlightKey)
			m.mu.Unlock()
		}()

		if !priority {
			select {
			case m.mediaPrefetchSem <- struct{}{}:
				defer func() { <-m.mediaPrefetchSem }()
			case <-m.rootCtx.Done():
				return
			}
			if !m.isMediaPrefetchRelevant(id, peer) {
				return
			}
			// Re-check local cache & re-hydrate FileReference after waiting in queue.
			m.mu.Lock()
			if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
				if cachedThumb, found := rt.Cache.LookupMedia(thumbKey); found {
					delete(m.mediaFailed, inFlightKey)
					m.mu.Unlock()
					m.updateMessageThumbPath(id, peer, msg.StableKey(), cachedThumb, 0, 0, 0)
					return
				}
				mediaCopy = latestCachedMediaLocatorLocked(rt, peer, msg.ID, mediaCopy)
				mediaCopy.ThumbFileKey = thumbKey
			}
			m.mu.Unlock()
		}

		var (
			thumbPath string
			durSec    float64
			w, h      int
			err       error
		)
		if mediaCopy.LocalPath != "" && (mediaCopy.Kind == domain.MediaVideo || mediaCopy.IsWebM() || mediaCopy.IsVideoSticker()) {
			durSec, w, h, thumbPath, err = ExtractVideoPreview(mediaCopy.LocalPath, destPath)
		}
		if thumbPath == "" && mediaCopy.ThumbSize != "" {
			ctx, cancel := context.WithTimeout(m.rootCtx, 30*time.Second)
			defer cancel()
			thumbPath, mediaCopy, err = m.downloadThumbnailWithFileRefRefresh(ctx, id, peer, b, msg, mediaCopy, destPath)
		}
		if err != nil || thumbPath == "" {
			m.mu.Lock()
			m.mediaFailed[inFlightKey] = true
			m.mu.Unlock()
			return
		}
		var sizeBytes int64
		if stat, serr := os.Stat(thumbPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		delete(m.mediaFailed, inFlightKey)
		if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
			_ = rt.Cache.PutMedia(thumbKey, thumbPath, "image/png", sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		m.mu.Unlock()

		m.updateMessageThumbPath(id, peer, msg.StableKey(), thumbPath, durSec, w, h)
	})
}

// EnsureMediaPreview lazily triggers an automatic background cache preview download for any visible
// photo, WebP image, WebM clip/sticker, or video thumbnail without mutating UI signals synchronously.
// Safe to call directly from UI render closures.
func (m *AccountManager) EnsureMediaPreview(msg domain.Message) {
	if msg.Media == nil {
		return
	}
	media := *msg.Media
	if media.Downloading || media.Error != "" {
		return
	}
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	if shouldAutoPreviewFull(media) {
		if media.LocalPath == "" {
			m.downloadMediaToCache(id, peer, msg, false)
			return
		}
	}

	if needsThumbUpgrade(media) && (media.ThumbSize != "" || (media.LocalPath != "" && (media.Kind == domain.MediaVideo || media.IsWebM()))) {
		m.downloadThumbnailToCache(id, peer, msg, false)
	}
}

// RetryMediaPreview clears any prior failure marker for msg and retries preview download with high priority.
func (m *AccountManager) RetryMediaPreview(msg domain.Message) {
	if msg.Media == nil {
		return
	}
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}
	if peer.IsZero() {
		return
	}
	m.mu.Lock()
	id := m.activeID
	fileKey := msg.Media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("msg_%d_%s", msg.StableKey(), msg.Media.FileName)
	}
	delete(m.mediaFailed, string(id)+":media:"+fileKey)
	if msg.Media.ThumbFileKey != "" {
		delete(m.mediaFailed, string(id)+":thumb:"+msg.Media.ThumbFileKey)
	}
	m.mu.Unlock()

	m.downloadMediaToCache(id, peer, msg, true)
}

func (m *AccountManager) autoPrefetchMedia(id domain.AccountID, peer domain.PeerKey, msgs []domain.Message) {
	// Queue newest messages first so visible bottom items finish downloading first;
	// bounded concurrency (mediaPrefetchSem) & deduplication (mediaInFlight) prevent flooding
	// while removing the old 6-photo limit that left older photos stuck behind a manual button.
	for i := len(msgs) - 1; i >= 0; i-- {
		msg := msgs[i]
		if msg.Media == nil {
			continue
		}
		m.mu.Lock()
		isActive := m.activeID == id
		m.mu.Unlock()
		if !isActive {
			return
		}

		media := *msg.Media
		if shouldAutoPreviewFull(media) {
			if media.LocalPath == "" {
				m.downloadMediaToCache(id, peer, msg, false)
			} else if _, err := os.Stat(media.LocalPath); os.IsNotExist(err) {
				cp := msg
				mCopy := media
				mCopy.LocalPath = ""
				cp.Media = &mCopy
				m.downloadMediaToCache(id, peer, cp, false)
			}
		}

		if needsThumbUpgrade(media) && (media.ThumbSize != "" || (media.LocalPath != "" && (media.Kind == domain.MediaVideo || media.IsWebM()))) {
			if media.Kind == domain.MediaVideo || media.Kind == domain.MediaSticker || media.IsPreviewableImage() || media.IsPreviewableVideo() {
				m.downloadThumbnailToCache(id, peer, msg, false)
			}
		}
	}
}

// autoPrefetchDialogAvatars downloads missing profile photos for visible dialogs concurrently
// (bounded to 4 workers) and persists them into the account's SQLite media LRU cache.
func (m *AccountManager) autoPrefetchDialogAvatars(id domain.AccountID, dialogs []domain.Dialog) {
	type avatarJob struct {
		peer    domain.PeerKey
		photoID int64
		dcID    int
		fileKey string
	}

	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	mediaDir := rt.Cache.MediaDir()

	jobs := make([]avatarJob, 0, min(len(dialogs), 60))
	for _, d := range dialogs {
		if len(jobs) >= 60 {
			break
		}
		if d.AvatarPhotoID == 0 || d.AvatarLocalPath != "" {
			continue
		}
		key := d.AvatarFileKey
		if key == "" {
			key = fmt.Sprintf("avatar_%s_%d", d.Peer.String(), d.AvatarPhotoID)
		}
		inFlightKey := string(id) + ":" + key
		if m.avatarInFlight[inFlightKey] {
			continue
		}
		m.avatarInFlight[inFlightKey] = true
		jobs = append(jobs, avatarJob{
			peer:    d.Peer,
			photoID: d.AvatarPhotoID,
			dcID:    d.AvatarDCID,
			fileKey: key,
		})
	}
	m.mu.Unlock()

	if len(jobs) == 0 {
		return
	}

	jobCh := make(chan avatarJob, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	workers := min(4, len(jobs))
	for w := 0; w < workers; w++ {
		m.goRun(func() {
			for job := range jobCh {
				inFlightKey := string(id) + ":" + job.fileKey
				func() {
					defer func() {
						m.mu.Lock()
						delete(m.avatarInFlight, inFlightKey)
						m.mu.Unlock()
					}()

					m.mu.Lock()
					stillActive := m.activeID == id
					rt, ok := m.runtimes[id]
					var cachedPath string
					var found bool
					if ok && rt.Cache != nil {
						cachedPath, found = rt.Cache.LookupMedia(job.fileKey)
					}
					m.mu.Unlock()
					if !stillActive || !ok {
						return
					}
					if found && cachedPath != "" {
						m.updateDialogAvatarPath(id, job.peer, job.fileKey, cachedPath)
						return
					}

					destPath := filepath.Join(mediaDir, sanitizeFileName(job.fileKey+".jpg"))
					ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
					localPath, err := b.DownloadPeerAvatar(ctx, job.peer, job.photoID, job.dcID, destPath)
					cancel()
					if err != nil || localPath == "" {
						return
					}

					var sizeBytes int64
					if stat, serr := os.Stat(localPath); serr == nil {
						sizeBytes = stat.Size()
					}
					m.mu.Lock()
					if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
						_ = rt.Cache.PutMedia(job.fileKey, localPath, "image/jpeg", sizeBytes)
						_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
					}
					m.mu.Unlock()

					m.updateDialogAvatarPath(id, job.peer, job.fileKey, localPath)
				}()
			}
		})
	}
}

func (m *AccountManager) updateDialogAvatarPath(id domain.AccountID, peer domain.PeerKey, fileKey, localPath string) {
	if fileKey != "" && localPath != "" {
		m.recordAvatarPath(fileKey, localPath)
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	changed := false
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			if dialogs[i].AvatarFileKey == "" || dialogs[i].AvatarFileKey == fileKey {
				if dialogs[i].AvatarLocalPath != localPath {
					dialogs[i].AvatarLocalPath = localPath
					changed = true
				}
			}
			break
		}
	}
	if changed {
		_ = rt.Cache.SaveDialogs(dialogs)
	}
	stillActive := m.activeID == id
	m.mu.Unlock()

	if changed && stillActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id {
				return
			}
			m.mu.Lock()
			var latest []domain.Dialog
			if rt, ok := m.runtimes[id]; ok && m.activeID == id && rt.Cache != nil {
				latest = rt.Cache.Dialogs()
			}
			m.mu.Unlock()
			if latest != nil {
				m.State.Dialogs.Set(latest)
			}
		})
	}
}

// ResolveAvatarPath returns the cached local file path for a peer/sender avatar using the
// lock-light in-memory avatar table first, falling back to fallbackPath.
func (m *AccountManager) ResolveAvatarPath(fileKey, fallbackPath string) string {
	if fileKey != "" {
		m.avatarMu.RLock()
		p := m.avatarPaths[fileKey]
		m.avatarMu.RUnlock()
		if p != "" {
			return p
		}
	}
	return fallbackPath
}

func (m *AccountManager) recordAvatarPath(fileKey, localPath string) bool {
	if fileKey == "" || localPath == "" {
		return false
	}
	m.avatarMu.Lock()
	changed := m.avatarPaths[fileKey] != localPath
	m.avatarPaths[fileKey] = localPath
	m.avatarMu.Unlock()
	return changed
}

func (m *AccountManager) clearAvatarCache() {
	m.avatarMu.Lock()
	m.avatarPaths = make(map[string]string)
	m.avatarMu.Unlock()
	m.notifyAvatarReady()
}

func (m *AccountManager) notifyAvatarReady() {
	if !m.avatarNotifyPending.CompareAndSwap(false, true) {
		return
	}
	m.post(func() {
		m.avatarNotifyPending.Store(false)
		m.State.AvatarVersion.Update(func(v uint64) uint64 { return v + 1 })
	})
}

// autoPrefetchSenderAvatars downloads missing profile photos for unique incoming message senders
// (especially group/supergroup members) concurrently without triggering full message-list rebuilds.
func (m *AccountManager) autoPrefetchSenderAvatars(id domain.AccountID, peer domain.PeerKey, msgs []domain.Message) {
	if len(msgs) == 0 {
		return
	}
	type senderAvatarJob struct {
		senderPeer domain.PeerKey
		photoID    int64
		dcID       int
		fileKey    string
	}

	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	mediaDir := rt.Cache.MediaDir()

	seen := make(map[string]bool, 16)
	jobs := make([]senderAvatarJob, 0, 16)
	recordedAny := false
	// Scan newest messages first so currently visible group members get avatars first.
	for i := len(msgs) - 1; i >= 0; i-- {
		if len(jobs) >= 40 {
			break
		}
		msg := msgs[i]
		if msg.Outgoing || msg.SenderAvatarPhotoID == 0 {
			continue
		}
		senderPeer := msg.EffectiveSenderPeer()
		if senderPeer.IsZero() {
			continue
		}
		fileKey := msg.SenderAvatarFileKey
		if fileKey == "" {
			fileKey = fmt.Sprintf("avatar_%s_%d_%d", senderPeer.Type, senderPeer.ID, msg.SenderAvatarPhotoID)
		}
		if seen[fileKey] {
			continue
		}
		seen[fileKey] = true

		if msg.SenderAvatarLocalPath != "" {
			if m.recordAvatarPath(fileKey, msg.SenderAvatarLocalPath) {
				recordedAny = true
			}
			continue
		}
		if m.ResolveAvatarPath(fileKey, "") != "" {
			continue
		}
		inFlightKey := string(id) + ":sender:" + fileKey
		if m.avatarInFlight[inFlightKey] {
			continue
		}
		m.avatarInFlight[inFlightKey] = true
		jobs = append(jobs, senderAvatarJob{
			senderPeer: senderPeer,
			photoID:    msg.SenderAvatarPhotoID,
			dcID:       msg.SenderAvatarDCID,
			fileKey:    fileKey,
		})
	}
	m.mu.Unlock()

	if recordedAny {
		m.notifyAvatarReady()
	}

	if len(jobs) == 0 {
		return
	}

	jobCh := make(chan senderAvatarJob, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	workers := min(4, len(jobs))
	for w := 0; w < workers; w++ {
		m.goRun(func() {
			for job := range jobCh {
				inFlightKey := string(id) + ":sender:" + job.fileKey
				func() {
					defer func() {
						m.mu.Lock()
						delete(m.avatarInFlight, inFlightKey)
						m.mu.Unlock()
					}()

					if !m.isMediaPrefetchRelevant(id, peer) {
						return
					}

					m.mu.Lock()
					rt, ok := m.runtimes[id]
					var cachedPath string
					var found bool
					if ok && rt.Cache != nil {
						cachedPath, found = rt.Cache.LookupMedia(job.fileKey)
					}
					m.mu.Unlock()
					if !ok {
						return
					}
					if found && cachedPath != "" {
						if m.bitmaps != nil {
							_, _ = m.bitmaps.Load(cachedPath, 64)
						}
						if m.recordAvatarPath(job.fileKey, cachedPath) {
							m.notifyAvatarReady()
						}
						return
					}

					destPath := filepath.Join(mediaDir, sanitizeFileName(job.fileKey+".jpg"))
					ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
					localPath, err := b.DownloadPeerAvatar(ctx, job.senderPeer, job.photoID, job.dcID, destPath)
					cancel()
					if err != nil || localPath == "" {
						return
					}

					var sizeBytes int64
					if stat, serr := os.Stat(localPath); serr == nil {
						sizeBytes = stat.Size()
					}
					m.mu.Lock()
					stillActive := m.activeID == id
					if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
						_ = rt.Cache.PutMedia(job.fileKey, localPath, "image/jpeg", sizeBytes)
						_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
					}
					m.mu.Unlock()

					if !stillActive {
						return
					}
					// Pre-decode the 64px avatar bitmap on this worker goroutine so UI renders it immediately with zero stutter.
					if m.bitmaps != nil {
						_, _ = m.bitmaps.Load(localPath, 64)
					}
					if m.recordAvatarPath(job.fileKey, localPath) {
						m.notifyAvatarReady()
					}
				}()
			}
		})
	}
}

// prefetchAccountAvatar downloads the active account's own Telegram profile photo (if not cached on disk),
// persists AvatarLocalPath in accounts.json so it stays visible even when the account later sleeps,
// and refreshes State.Accounts immediately.
func (m *AccountManager) prefetchAccountAvatar(id domain.AccountID) {
	if id == "" {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt == nil || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return
	}
	prof := rt.Profile
	if prof.UserID == 0 || prof.AvatarPhotoID == 0 {
		m.mu.Unlock()
		return
	}
	if prof.AvatarLocalPath != "" {
		if info, err := os.Stat(prof.AvatarLocalPath); err == nil && !info.IsDir() {
			m.mu.Unlock()
			return
		}
	}
	fileKey := prof.AvatarFileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("avatar_self_%d_%d", prof.UserID, prof.AvatarPhotoID)
	}
	if cachedPath, found := rt.Cache.LookupMedia(fileKey); found && cachedPath != "" {
		m.mu.Unlock()
		m.updateAccountAvatarPath(id, fileKey, cachedPath)
		return
	}
	inFlightKey := string(id) + ":self:" + fileKey
	if m.avatarInFlight[inFlightKey] {
		m.mu.Unlock()
		return
	}
	m.avatarInFlight[inFlightKey] = true
	b := rt.Backend
	mediaDir := rt.Cache.MediaDir()
	peer := domain.PeerKey{Type: domain.PeerUser, ID: prof.UserID}
	photoID := prof.AvatarPhotoID
	dcID := prof.AvatarDCID
	m.mu.Unlock()

	m.goRun(func() {
		defer func() {
			m.mu.Lock()
			delete(m.avatarInFlight, inFlightKey)
			m.mu.Unlock()
		}()

		destPath := filepath.Join(mediaDir, sanitizeFileName(fileKey+".jpg"))
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		localPath, err := b.DownloadPeerAvatar(ctx, peer, photoID, dcID, destPath)
		cancel()
		if err != nil || localPath == "" {
			return
		}

		var sizeBytes int64
		if stat, serr := os.Stat(localPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		if rt, ok := m.runtimes[id]; ok && rt != nil && rt.Cache != nil {
			_ = rt.Cache.PutMedia(fileKey, localPath, "image/jpeg", sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		m.mu.Unlock()

		m.updateAccountAvatarPath(id, fileKey, localPath)
	})
}

func (m *AccountManager) updateAccountAvatarPath(id domain.AccountID, fileKey, localPath string) {
	if id == "" || localPath == "" {
		return
	}
	m.mu.Lock()
	changed := false
	if rt, ok := m.runtimes[id]; ok && rt != nil {
		if rt.Profile.AvatarFileKey == "" || rt.Profile.AvatarFileKey == fileKey {
			if rt.Profile.AvatarLocalPath != localPath || rt.Profile.AvatarFileKey != fileKey {
				rt.Profile.AvatarFileKey = fileKey
				rt.Profile.AvatarLocalPath = localPath
				changed = true
			}
		}
	}
	if m.registry != nil {
		_ = m.registry.Update(func(c *storage.GlobalConfig) {
			for i := range c.Accounts {
				if c.Accounts[i].ID == id {
					if c.Accounts[i].AvatarFileKey == "" || c.Accounts[i].AvatarFileKey == fileKey {
						if c.Accounts[i].AvatarLocalPath != localPath || c.Accounts[i].AvatarFileKey != fileKey {
							c.Accounts[i].AvatarFileKey = fileKey
							c.Accounts[i].AvatarLocalPath = localPath
							changed = true
						}
					}
					break
				}
			}
		})
	}
	m.mu.Unlock()

	if changed {
		m.refreshAccountListAsync()
	}
}

func (m *AccountManager) updateMessageThumbPath(id domain.AccountID, peer domain.PeerKey, stableKey int64, thumbPath string, durSec float64, w, h int) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	msgs := rt.Cache.Messages(peer)
	changed := false
	for i := range msgs {
		if msgs[i].StableKey() == stableKey && msgs[i].Media != nil {
			msgs[i].Media.ThumbLocalPath = thumbPath
			if durSec > 0 && msgs[i].Media.Duration <= 0 {
				msgs[i].Media.Duration = durSec
			}
			if w > 0 && msgs[i].Media.Width == 0 {
				msgs[i].Media.Width = w
			}
			if h > 0 && msgs[i].Media.Height == 0 {
				msgs[i].Media.Height = h
			}
			changed = true
			break
		}
	}
	if changed {
		_ = rt.Cache.SaveMessages(peer, msgs)
	}
	stillActive := m.activeID == id
	m.mu.Unlock()

	if changed && stillActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == id && m.State.ActivePeer.Peek() == peer {
				m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, msgs))
			}
			if m.State.LightboxOpen.Peek() && m.State.LightboxMsgKey.Peek() == stableKey && m.State.LightboxThumbPath.Peek() == "" {
				m.State.LightboxThumbPath.Set(thumbPath)
			}
		})
	}
}

func (m *AccountManager) updateMessageMediaProgress(id domain.AccountID, peer domain.PeerKey, stableKey int64, progress float64, localPath string, downloading bool, errText string) {
	persist := !downloading || localPath != "" || errText != ""
	progressKey := fmt.Sprintf("%s:%s:%d", id, peer.String(), stableKey)

	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	if !persist {
		now := time.Now()
		if prev, ok := m.mediaProgressLast[progressKey]; ok &&
			now.Sub(prev.at) < 100*time.Millisecond &&
			progress-prev.progress < 0.05 && progress < 1 {
			m.mu.Unlock()
			return
		}
		m.mediaProgressLast[progressKey] = progressThrottleEntry{at: now, progress: progress}
	} else {
		delete(m.mediaProgressLast, progressKey)
	}

	m.setMediaRuntimeLocked(id, peer, stableKey, progress, downloading, errText)

	var (
		msgs    []domain.Message
		changed bool
	)
	if persist {
		msgs = rt.Cache.Messages(peer)
		for i := range msgs {
			if msgs[i].StableKey() == stableKey && msgs[i].Media != nil {
				msgs[i].Media.Progress = progress
				msgs[i].Media.Downloading = downloading
				msgs[i].Media.Error = errText
				if localPath != "" {
					msgs[i].Media.LocalPath = localPath
				}
				if errText != "" && msgs[i].Status == domain.StatusSending {
					msgs[i].Status = domain.StatusFailed
				}
				changed = true
				break
			}
		}
		if changed {
			_ = rt.Cache.SaveMessages(peer, msgs)
		}
	} else {
		changed = true
	}
	stillActive := m.activeID == id
	m.mu.Unlock()

	if changed && stillActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == id && m.State.ActivePeer.Peek() == peer {
				m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, msgs))
			}
			if m.State.LightboxOpen.Peek() && m.State.LightboxMsgKey.Peek() == stableKey {
				m.State.LightboxDownloading.Set(downloading)
				m.State.LightboxProgress.Set(progress)
				m.State.LightboxError.Set(errText)
				if localPath != "" {
					m.State.LightboxPath.Set(localPath)
				}
			}
		})
	}
}

// OpenMediaLightbox opens the unified photo/sticker/video preview lightbox for a chat message.
// For streamable uncached videos (MP4/MOV/MKV/AVI) when the backend supports random-access chunks,
// it immediately launches a local HTTP Range progressive stream ("边下边播") while caching in the background.
func (m *AccountManager) OpenMediaLightbox(msg domain.Message) {
	if msg.Media == nil {
		return
	}
	media := *msg.Media
	var kind domain.MediaKind
	switch {
	case media.IsPreviewableVideo():
		kind = domain.MediaVideo
	case media.IsPreviewableImage():
		kind = domain.MediaPhoto
	case media.Kind == domain.MediaSticker && media.ThumbLocalPath != "":
		kind = domain.MediaPhoto
	default:
		return
	}

	m.stopActiveVideoStream()

	localPath := media.LocalPath
	if localPath != "" {
		if _, err := os.Stat(localPath); err != nil {
			localPath = ""
		}
	}
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}
	m.mu.Lock()
	id := m.activeID
	if localPath == "" && media.FileKey != "" {
		if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
			if cachedPath, found := rt.Cache.LookupMedia(media.FileKey); found {
				localPath = cachedPath
			}
		}
	}
	m.mu.Unlock()

	streamURL := ""
	if localPath == "" && kind == domain.MediaVideo && canStreamVideo(media) {
		if url, ok := m.startVideoStream(id, peer, msg, media); ok {
			streamURL = url
		}
	}

	needsDownload := localPath == "" && streamURL == "" && !media.Downloading && !(media.IsTGS() && media.ThumbLocalPath != "")
	displayPath := localPath
	if displayPath == "" && media.IsTGS() && media.ThumbLocalPath != "" {
		displayPath = media.ThumbLocalPath
	}

	title := media.FileName
	if title == "" {
		if kind == domain.MediaVideo {
			title = "视频预览"
		} else {
			title = "图片预览"
		}
	}
	errText := media.Error
	if needsDownload || streamURL != "" {
		errText = ""
	}
	m.post(func() {
		m.State.LightboxKind.Set(kind)
		m.State.LightboxMsgKey.Set(msg.StableKey())
		m.State.LightboxPath.Set(displayPath)
		m.State.LightboxStreamURL.Set(streamURL)
		m.State.LightboxThumbPath.Set(media.ThumbLocalPath)
		m.State.LightboxTitle.Set(title)
		m.State.LightboxCaption.Set(msg.Text)
		m.State.LightboxDuration.Set(media.Duration)
		m.State.LightboxError.Set(errText)
		m.State.LightboxDownloading.Set(media.Downloading || needsDownload || streamURL != "")
		if displayPath != "" {
			m.State.LightboxProgress.Set(1)
		} else if streamURL != "" {
			m.State.LightboxProgress.Set(0.02)
		} else if media.Downloading {
			m.State.LightboxProgress.Set(media.Progress)
		} else {
			m.State.LightboxProgress.Set(0.05)
		}
		m.State.LightboxOpen.Set(true)
	})
	if needsDownload {
		cp := msg
		mCopy := media
		mCopy.LocalPath = ""
		cp.Media = &mCopy
		m.downloadMediaToCache(id, peer, cp, true)
	}
}

// OpenLightbox displays a local image or video file in the full-window preview modal (e.g., staged composer files).
func (m *AccountManager) OpenLightbox(localPath, caption string) {
	if localPath == "" {
		return
	}
	m.stopActiveVideoStream()
	kind := domain.MediaPhoto
	if IsVideoPath(localPath) {
		kind = domain.MediaVideo
	}
	m.post(func() {
		m.State.LightboxKind.Set(kind)
		m.State.LightboxMsgKey.Set(0)
		m.State.LightboxPath.Set(localPath)
		m.State.LightboxStreamURL.Set("")
		m.State.LightboxThumbPath.Set("")
		m.State.LightboxTitle.Set(filepath.Base(localPath))
		m.State.LightboxCaption.Set(caption)
		m.State.LightboxDuration.Set(0)
		m.State.LightboxDownloading.Set(false)
		m.State.LightboxProgress.Set(1)
		m.State.LightboxError.Set("")
		m.State.LightboxOpen.Set(true)
	})
}

// NavigateLightbox moves to the previous (-1) or next (+1) photo/video message in the active conversation.
func (m *AccountManager) NavigateLightbox(delta int) {
	if delta == 0 {
		return
	}
	curKey := m.State.LightboxMsgKey.Peek()
	if curKey == 0 {
		return
	}
	gallery := m.previewableMediaMessages()
	if len(gallery) <= 1 {
		return
	}
	idx := -1
	for i, item := range gallery {
		if item.StableKey() == curKey {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	next := idx + delta
	if next < 0 || next >= len(gallery) {
		return
	}
	m.OpenMediaLightbox(gallery[next])
}

// LightboxGalleryInfo returns the 1-based position and total count of previewable images & videos
// in the active conversation for the currently opened lightbox message.
func (m *AccountManager) LightboxGalleryInfo() (index, total int) {
	curKey := m.State.LightboxMsgKey.Get()
	if curKey == 0 {
		return 0, 0
	}
	msgs := m.State.Messages.Get()
	for _, msg := range msgs {
		if msg.Media == nil || (!msg.Media.IsPreviewableImage() && !msg.Media.IsPreviewableVideo()) {
			continue
		}
		total++
		if msg.StableKey() == curKey {
			index = total
		}
	}
	return index, total
}

func (m *AccountManager) previewableMediaMessages() []domain.Message {
	msgs := m.State.Messages.Peek()
	out := make([]domain.Message, 0, 8)
	for _, msg := range msgs {
		if msg.Media != nil && (msg.Media.IsPreviewableImage() || msg.Media.IsPreviewableVideo()) {
			out = append(out, msg)
		}
	}
	return out
}

// CloseLightbox closes the media preview modal and releases any active progressive video stream.
func (m *AccountManager) CloseLightbox() {
	m.stopActiveVideoStream()
	m.post(func() {
		m.State.LightboxOpen.Set(false)
		m.State.LightboxMsgKey.Set(0)
		m.State.LightboxStreamURL.Set("")
	})
}

// SearchCachedMessages executes a SQLite FTS5 + CJK substring search in the active account's local database.
func (m *AccountManager) SearchCachedMessages(peer domain.PeerKey, query string) []domain.Message {
	m.mu.Lock()
	rt, ok := m.runtimes[m.activeID]
	m.mu.Unlock()
	if !ok || rt.Cache == nil {
		return nil
	}
	return rt.Cache.SearchMessages(peer, query, 100)
}

func mediaSummaryLabel(a domain.MediaAttachment) string {
	switch {
	case a.Kind == domain.MediaPhoto:
		return "[图片]"
	case a.Kind == domain.MediaVideo && a.Animated:
		return "[GIF]"
	case a.Kind == domain.MediaVideo:
		return "[视频]"
	case a.Kind == domain.MediaVoice:
		return "[语音]"
	case a.Kind == domain.MediaSticker:
		return "[贴纸]"
	case a.FileName != "":
		return "[" + a.FileName + "]"
	default:
		return "[媒体消息]"
	}
}

func (m *AccountManager) syncDialogTopLocked(rt *AccountRuntime, peer domain.PeerKey, msgs []domain.Message) []domain.Dialog {
	dialogs := rt.Cache.Dialogs()
	updated := false
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			if len(msgs) == 0 {
				dialogs[i].LastMessageText = ""
				dialogs[i].LastMessageID = 0
			} else {
				last := msgs[len(msgs)-1]
				dialogs[i].LastMessageID = last.ID
				dialogs[i].LastMessageSender = last.SenderName
				dialogs[i].LastMessageAt = last.Date
				if last.Text != "" {
					dialogs[i].LastMessageText = last.Text
				} else if last.Media != nil {
					dialogs[i].LastMessageText = mediaSummaryLabel(*last.Media)
				}
			}
			dialogs[i].Draft = ""
			updated = true
			break
		}
	}
	if !updated {
		return nil
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	return dialogs
}

func sanitizeFileName(name string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return r.Replace(name)
}
