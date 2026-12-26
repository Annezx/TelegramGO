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

// DownloadMessageMedia downloads a message's photo, video, or file attachment to the account's isolated media/ folder.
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
	if ext == "" {
		switch msg.Media.Kind {
		case domain.MediaPhoto:
			ext = ".jpg"
		case domain.MediaVideo:
			ext = ".mp4"
		}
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

// DownloadMessageThumbnail downloads or extracts a lightweight preview poster frame for a video/document message.
func (m *AccountManager) DownloadMessageThumbnail(msg domain.Message) {
	if msg.Media == nil || msg.Media.ThumbLocalPath != "" {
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
	thumbKey := msg.Media.ThumbFileKey
	if thumbKey == "" {
		thumbKey = fmt.Sprintf("thumb_%d", msg.StableKey())
	}
	if cachedThumb, found := rt.Cache.LookupMedia(thumbKey); found {
		m.mu.Unlock()
		m.updateMessageThumbPath(id, peer, msg.StableKey(), cachedThumb, 0, 0, 0)
		return
	}
	destPath := filepath.Join(rt.Cache.MediaDir(), sanitizeFileName(thumbKey+".png"))
	b := rt.Backend
	mediaCopy := *msg.Media
	mediaCopy.ThumbFileKey = thumbKey
	m.mu.Unlock()

	m.goRun(func() {
		var (
			thumbPath string
			durSec    float64
			w, h      int
			err       error
		)
		if mediaCopy.LocalPath != "" && mediaCopy.Kind == domain.MediaVideo {
			durSec, w, h, thumbPath, err = ExtractVideoPreview(mediaCopy.LocalPath, destPath)
		}
		if thumbPath == "" && mediaCopy.ThumbSize != "" {
			ctx, cancel := context.WithTimeout(m.rootCtx, 30*time.Second)
			defer cancel()
			thumbPath, err = b.DownloadThumbnail(ctx, mediaCopy, destPath)
		}
		if err != nil || thumbPath == "" {
			return
		}
		var sizeBytes int64
		if stat, serr := os.Stat(thumbPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		if rt, ok := m.runtimes[id]; ok {
			_ = rt.Cache.PutMedia(thumbKey, thumbPath, "image/png", sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		m.mu.Unlock()

		m.updateMessageThumbPath(id, peer, msg.StableKey(), thumbPath, durSec, w, h)
	})
}

func (m *AccountManager) autoPrefetchMedia(id domain.AccountID, peer domain.PeerKey, msgs []domain.Message) {
	photosPrefetched := 0
	videoThumbsPrefetched := 0
	for i := len(msgs) - 1; i >= 0 && (photosPrefetched < 6 || videoThumbsPrefetched < 6); i-- {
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
		switch msg.Media.Kind {
		case domain.MediaPhoto:
			if msg.Media.LocalPath == "" && photosPrefetched < 6 {
				photosPrefetched++
				m.DownloadMessageMedia(msg)
			}
		case domain.MediaVideo:
			if msg.Media.ThumbLocalPath == "" && (msg.Media.ThumbSize != "" || msg.Media.LocalPath != "") && videoThumbsPrefetched < 6 {
				videoThumbsPrefetched++
				m.DownloadMessageThumbnail(msg)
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
			if m.State.ActivePeer.Peek() == peer {
				m.mu.Lock()
				var latest []domain.Message
				if rt, ok := m.runtimes[id]; ok && m.activeID == id && rt.Cache != nil {
					latest = rt.Cache.Messages(peer)
				}
				m.mu.Unlock()
				if latest != nil {
					m.State.Messages.Set(latest)
				}
			}
			if m.State.LightboxOpen.Peek() && m.State.LightboxMsgKey.Peek() == stableKey && m.State.LightboxThumbPath.Peek() == "" {
				m.State.LightboxThumbPath.Set(thumbPath)
			}
		})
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
				m.mu.Lock()
				var latest []domain.Message
				if rt, ok := m.runtimes[id]; ok && m.activeID == id && rt.Cache != nil {
					latest = rt.Cache.Messages(peer)
				}
				m.mu.Unlock()
				if latest != nil {
					m.State.Messages.Set(latest)
				}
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

// OpenMediaLightbox opens the unified photo/video preview lightbox for a chat message.
// If the full image or video is not yet downloaded locally, it opens immediately with poster/progress
// and starts downloading in the background.
func (m *AccountManager) OpenMediaLightbox(msg domain.Message) {
	if msg.Media == nil {
		return
	}
	media := *msg.Media
	kind := media.Kind
	if kind != domain.MediaPhoto && kind != domain.MediaVideo {
		return
	}
	needsDownload := media.LocalPath == "" && !media.Downloading
	title := media.FileName
	if title == "" {
		if kind == domain.MediaVideo {
			title = "视频预览"
		} else {
			title = "图片预览"
		}
	}
	m.post(func() {
		m.State.LightboxKind.Set(kind)
		m.State.LightboxMsgKey.Set(msg.StableKey())
		m.State.LightboxPath.Set(media.LocalPath)
		m.State.LightboxThumbPath.Set(media.ThumbLocalPath)
		m.State.LightboxTitle.Set(title)
		m.State.LightboxCaption.Set(msg.Text)
		m.State.LightboxDuration.Set(media.Duration)
		m.State.LightboxError.Set(media.Error)
		m.State.LightboxDownloading.Set(media.Downloading || needsDownload)
		if media.LocalPath != "" {
			m.State.LightboxProgress.Set(1)
		} else if media.Downloading {
			m.State.LightboxProgress.Set(media.Progress)
		} else {
			m.State.LightboxProgress.Set(0.05)
		}
		m.State.LightboxOpen.Set(true)
	})
	if needsDownload {
		m.DownloadMessageMedia(msg)
	}
}

// OpenLightbox displays a local image or video file in the full-window preview modal (e.g., staged composer files).
func (m *AccountManager) OpenLightbox(localPath, caption string) {
	if localPath == "" {
		return
	}
	kind := domain.MediaPhoto
	if IsVideoPath(localPath) {
		kind = domain.MediaVideo
	}
	m.post(func() {
		m.State.LightboxKind.Set(kind)
		m.State.LightboxMsgKey.Set(0)
		m.State.LightboxPath.Set(localPath)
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

// CloseLightbox closes the media preview modal.
func (m *AccountManager) CloseLightbox() {
	m.post(func() {
		m.State.LightboxOpen.Set(false)
		m.State.LightboxMsgKey.Set(0)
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
