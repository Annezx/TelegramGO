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
)

const mediaCacheMaxBytes = 256 << 20 // 256 MiB disk LRU cap per account

// LoadBitmap returns a scaled *ui.Bitmap from the shared bounded LRU cache.
func (m *AccountManager) LoadBitmap(path string, maxSide int) (*ui.Bitmap, error) {
	if m.bitmaps == nil {
		return nil, os.ErrNotExist
	}
	return m.bitmaps.Load(path, maxSide)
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
func (m *AccountManager) AttachFile(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	stat, err := os.Stat(path)
	if err != nil || stat.IsDir() {
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	isImg := ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" || ext == ".gif" || ext == ".bmp"
	m.post(func() {
		m.State.EditingMsgID.Set(0)
		m.State.EditingPreview.Set("")
		m.State.PendingFilePath.Set(path)
		m.State.PendingFileName.Set(filepath.Base(path))
		m.State.PendingFileIsImg.Set(isImg)
	})
}

// ClearPendingFile removes the staged attachment from the composer bar.
func (m *AccountManager) ClearPendingFile() {
	m.post(func() {
		m.State.PendingFilePath.Set("")
		m.State.PendingFileName.Set("")
		m.State.PendingFileIsImg.Set(false)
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
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" || ext == ".gif" || ext == ".bmp" {
		kind = domain.MediaPhoto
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
			Kind:        kind,
			FileKey:     fmt.Sprintf("pending_%d_%s", -localID, baseName),
			FileName:    baseName,
			MimeType:    mimeType,
			SizeBytes:   stat.Size(),
			LocalPath:   filePath,
			Caption:     caption,
			Progress:    0.1,
			Downloading: true,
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
				if sent != nil {
					cur[i].ID = sent.ID
					cur[i].Date = sent.Date
					cur[i].Status = domain.StatusSent
					if sent.Media != nil {
						cur[i].Media = sent.Media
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

// DownloadMessageMedia downloads a message's photo or file attachment to the account's isolated media/ folder.
func (m *AccountManager) DownloadMessageMedia(msg domain.Message) {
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
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}

	fileKey := msg.Media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("msg_%d_%s", msg.ID, msg.Media.FileName)
	}

	// Fast-path: check SQLite media LRU cache on disk first.
	if cachedPath, found := rt.Cache.LookupMedia(fileKey); found {
		m.mu.Unlock()
		m.updateMessageMediaProgress(id, peer, msg.StableKey(), 1, cachedPath, false, "")
		return
	}

	ext := filepath.Ext(msg.Media.FileName)
	if ext == "" && msg.Media.Kind == domain.MediaPhoto {
		ext = ".jpg"
	}
	safeName := sanitizeFileName(fileKey + ext)
	destPath := filepath.Join(rt.Cache.MediaDir(), safeName)
	b := rt.Backend
	mediaCopy := *msg.Media
	mediaCopy.FileKey = fileKey
	m.mu.Unlock()

	m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0.05, "", true, "")

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 2*time.Minute)
		defer cancel()
		localPath, err := b.DownloadMedia(ctx, mediaCopy, destPath, func(p float64) {
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), p, "", true, "")
		})
		if err != nil {
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0, "", false, err.Error())
			return
		}
		var sizeBytes int64
		if stat, serr := os.Stat(localPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		if rt, ok := m.runtimes[id]; ok {
			_ = rt.Cache.PutMedia(fileKey, localPath, mediaCopy.MimeType, sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		m.mu.Unlock()

		m.updateMessageMediaProgress(id, peer, msg.StableKey(), 1, localPath, false, "")
	})
}

func (m *AccountManager) autoPrefetchPhotos(id domain.AccountID, peer domain.PeerKey, msgs []domain.Message) {
	prefetched := 0
	for i := len(msgs) - 1; i >= 0 && prefetched < 6; i-- {
		msg := msgs[i]
		if msg.Media == nil || msg.Media.Kind != domain.MediaPhoto || msg.Media.LocalPath != "" {
			continue
		}
		prefetched++
		m.mu.Lock()
		isActive := m.activeID == id
		m.mu.Unlock()
		if !isActive {
			return
		}
		m.DownloadMessageMedia(msg)
	}
}

func (m *AccountManager) updateMessageMediaProgress(id domain.AccountID, peer domain.PeerKey, stableKey int64, progress float64, localPath string, downloading bool, errText string) {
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
	stillActive := m.activeID == id
	m.mu.Unlock()

	if changed && stillActive {
		m.post(func() {
			if m.State.ActivePeer.Peek() == peer {
				m.State.Messages.Set(msgs)
			}
		})
	}
}

// OpenLightbox displays a downloaded image in the full-window preview modal.
func (m *AccountManager) OpenLightbox(localPath, caption string) {
	if localPath == "" {
		return
	}
	m.post(func() {
		m.State.LightboxPath.Set(localPath)
		m.State.LightboxCaption.Set(caption)
		m.State.LightboxOpen.Set(true)
	})
}

// CloseLightbox closes the image preview modal.
func (m *AccountManager) CloseLightbox() {
	m.post(func() {
		m.State.LightboxOpen.Set(false)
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
					dialogs[i].LastMessageText = "[" + last.Media.FileName + "]"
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
