package app

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
)

const maxFileReferenceRefreshRetries = 2

// isFileReferenceExpiredError reports whether err is a Telegram MTProto 400 FILE_REFERENCE_*
// error (such as FILE_REFERENCE_EXPIRED, FILE_REFERENCE_EMPTY, FILE_REFERENCE_INVALID, or
// FILE_REFERENCE_<N>_EXPIRED) that can be recovered by refetching the parent message.
func isFileReferenceExpiredError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToUpper(err.Error()), "FILE_REFERENCE_")
}

func formatMediaDownloadError(err error) string {
	if err == nil {
		return ""
	}
	if isFileReferenceExpiredError(err) {
		return "文件引用已过期且无法刷新（原消息可能已被删除或无权访问）"
	}
	return err.Error()
}

func cloneBytes(in []byte) []byte {
	if len(in) == 0 {
		return nil
	}
	return append([]byte(nil), in...)
}

// mergeRefreshedMediaLocator updates volatile Telegram download locators (especially FileReference)
// from fresh onto base while preserving base's local cache keys, paths, filename, and UI state.
func mergeRefreshedMediaLocator(base, fresh domain.MediaAttachment) domain.MediaAttachment {
	out := base
	out.FileReference = cloneBytes(fresh.FileReference)
	if fresh.FileID != 0 {
		out.FileID = fresh.FileID
	}
	if fresh.AccessHash != 0 {
		out.AccessHash = fresh.AccessHash
	}
	if fresh.DCID != 0 {
		out.DCID = fresh.DCID
	}
	if fresh.ThumbSize != "" {
		out.ThumbSize = fresh.ThumbSize
	}
	if fresh.SizeBytes > 0 {
		out.SizeBytes = fresh.SizeBytes
	}
	return out
}

// latestCachedMediaLocatorLocked returns a copy of media updated with the freshest FileReference
// already stored in SQLite cache for (peer, msgID), preventing stale UI closures from reusing expired tokens.
func latestCachedMediaLocatorLocked(rt *AccountRuntime, peer domain.PeerKey, msgID int64, media domain.MediaAttachment) domain.MediaAttachment {
	media.FileReference = cloneBytes(media.FileReference)
	if rt == nil || rt.Cache == nil || peer.IsZero() || msgID <= 0 {
		return media
	}
	for _, cm := range rt.Cache.Messages(peer) {
		if cm.ID != msgID || cm.Media == nil {
			continue
		}
		if len(cm.Media.FileReference) > 0 && (media.FileID == 0 || cm.Media.FileID == 0 || cm.Media.FileID == media.FileID) {
			return mergeRefreshedMediaLocator(media, *cm.Media)
		}
		break
	}
	return media
}

func (m *AccountManager) updateMessageMediaReference(id domain.AccountID, peer domain.PeerKey, msgID int64, refreshed domain.MediaAttachment) {
	if peer.IsZero() || msgID <= 0 {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	msgs := rt.Cache.Messages(peer)
	changed := false
	for i := range msgs {
		if msgs[i].ID == msgID && msgs[i].Media != nil {
			updated := mergeRefreshedMediaLocator(*msgs[i].Media, refreshed)
			msgs[i].Media = &updated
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
		})
	}
}

// refreshMessageMediaReference obtains a fresh FileReference for msg, checking SQLite cache first
// (in case concurrent history sync or thumbnail refresh already updated it) and falling back to
// Telegram GetMessage / LoadHistoryWithOffset before persisting the refreshed locator.
func (m *AccountManager) refreshMessageMediaReference(
	ctx context.Context,
	id domain.AccountID,
	peer domain.PeerKey,
	b backend.Backend,
	msg domain.Message,
	failedMedia domain.MediaAttachment,
) (domain.MediaAttachment, bool) {
	if msg.ID <= 0 || peer.IsZero() || b == nil {
		return failedMedia, false
	}

	// Fast path: check if cache already received a newer FileReference while this download was running.
	m.mu.Lock()
	if rt, ok := m.runtimes[id]; ok {
		cached := latestCachedMediaLocatorLocked(rt, peer, msg.ID, failedMedia)
		if len(cached.FileReference) > 0 && !bytesEqual(cached.FileReference, failedMedia.FileReference) {
			m.mu.Unlock()
			return cached, true
		}
	}
	m.mu.Unlock()

	refreshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var freshMedia *domain.MediaAttachment
	if freshMsg, err := b.GetMessage(refreshCtx, peer, msg.ID); err == nil && freshMsg != nil && freshMsg.Media != nil {
		freshMedia = freshMsg.Media
	}
	if freshMedia == nil {
		// Fallback to LoadHistoryWithOffset around msg.ID if GetMessage returned empty.
		if hist, err := b.LoadHistoryWithOffset(refreshCtx, peer, msg.ID, -1, 3); err == nil {
			for _, hm := range hist {
				if hm.ID == msg.ID && hm.Media != nil {
					cp := *hm.Media
					freshMedia = &cp
					break
				}
			}
		}
	}
	if freshMedia == nil {
		return failedMedia, false
	}

	refreshed := mergeRefreshedMediaLocator(failedMedia, *freshMedia)
	// Avoid pointless retry loops when the server returned the exact same expired locator.
	if bytesEqual(refreshed.FileReference, failedMedia.FileReference) &&
		refreshed.AccessHash == failedMedia.AccessHash &&
		refreshed.DCID == failedMedia.DCID {
		return failedMedia, false
	}
	m.updateMessageMediaReference(id, peer, msg.ID, refreshed)
	return refreshed, true
}

// downloadMediaWithFileRefRefresh downloads media and transparently refreshes expired Telegram
// FileReferences (400 FILE_REFERENCE_EXPIRED) by refetching the parent message and retrying.
func (m *AccountManager) downloadMediaWithFileRefRefresh(
	ctx context.Context,
	id domain.AccountID,
	peer domain.PeerKey,
	b backend.Backend,
	msg domain.Message,
	media domain.MediaAttachment,
	destPath string,
	onProgress func(float64),
) (string, domain.MediaAttachment, error) {
	cur := media
	cur.FileReference = cloneBytes(cur.FileReference)

	for attempt := 0; attempt <= maxFileReferenceRefreshRetries; attempt++ {
		localPath, err := b.DownloadMedia(ctx, cur, destPath, onProgress)
		if err == nil {
			return localPath, cur, nil
		}
		if !isFileReferenceExpiredError(err) || attempt == maxFileReferenceRefreshRetries || ctx.Err() != nil {
			return "", cur, err
		}
		_ = os.Remove(destPath)
		_ = os.Remove(destPath + ".part")

		refreshed, ok := m.refreshMessageMediaReference(ctx, id, peer, b, msg, cur)
		if !ok {
			return "", cur, err
		}
		cur = refreshed
	}
	return "", cur, context.Canceled
}

// downloadThumbnailWithFileRefRefresh downloads a media thumbnail and transparently refreshes
// expired Telegram FileReferences before retrying.
func (m *AccountManager) downloadThumbnailWithFileRefRefresh(
	ctx context.Context,
	id domain.AccountID,
	peer domain.PeerKey,
	b backend.Backend,
	msg domain.Message,
	media domain.MediaAttachment,
	destPath string,
) (string, domain.MediaAttachment, error) {
	cur := media
	cur.FileReference = cloneBytes(cur.FileReference)

	for attempt := 0; attempt <= maxFileReferenceRefreshRetries; attempt++ {
		thumbPath, err := b.DownloadThumbnail(ctx, cur, destPath)
		if err == nil {
			return thumbPath, cur, nil
		}
		if !isFileReferenceExpiredError(err) || attempt == maxFileReferenceRefreshRetries || ctx.Err() != nil {
			return "", cur, err
		}
		_ = os.Remove(destPath)
		_ = os.Remove(destPath + ".part")

		refreshed, ok := m.refreshMessageMediaReference(ctx, id, peer, b, msg, cur)
		if !ok {
			return "", cur, err
		}
		cur = refreshed
	}
	return "", cur, context.Canceled
}

// mediaRuntimeStatus keeps transient per-message download UI state in memory because
// MediaAttachment.Downloading and MediaAttachment.Error are intentionally excluded from SQLite JSON.
type mediaRuntimeStatus struct {
	Downloading bool
	Progress    float64
	Error       string
}

func mediaRuntimeKey(id domain.AccountID, peer domain.PeerKey, stableKey int64) string {
	return string(id) + ":" + peer.String() + ":" + int64ToStr(stableKey)
}

func int64ToStr(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (m *AccountManager) setMediaRuntimeLocked(id domain.AccountID, peer domain.PeerKey, stableKey int64, progress float64, downloading bool, errText string) {
	if m.mediaRuntime == nil {
		m.mediaRuntime = make(map[string]mediaRuntimeStatus)
	}
	key := mediaRuntimeKey(id, peer, stableKey)
	if !downloading && errText == "" {
		delete(m.mediaRuntime, key)
		return
	}
	m.mediaRuntime[key] = mediaRuntimeStatus{
		Downloading: downloading,
		Progress:    progress,
		Error:       errText,
	}
}

func (m *AccountManager) applyMediaRuntimeLocked(id domain.AccountID, peer domain.PeerKey, msgs []domain.Message) {
	if len(m.mediaRuntime) == 0 || len(msgs) == 0 {
		return
	}
	for i := range msgs {
		if msgs[i].Media == nil {
			continue
		}
		if st, ok := m.mediaRuntime[mediaRuntimeKey(id, peer, msgs[i].StableKey())]; ok {
			msgs[i].Media.Downloading = st.Downloading
			msgs[i].Media.Progress = st.Progress
			msgs[i].Media.Error = st.Error
		}
	}
}

// clearMediaFailedForMessagesLocked clears prior failure markers for messages that just received
// fresh server metadata/FileReferences from history sync.
func (m *AccountManager) clearMediaFailedForMessagesLocked(id domain.AccountID, msgs []domain.Message) {
	prefix := string(id)
	for _, msg := range msgs {
		if msg.Media == nil {
			continue
		}
		if msg.Media.FileKey != "" {
			delete(m.mediaFailed, prefix+":media:"+msg.Media.FileKey)
		}
		if msg.Media.ThumbFileKey != "" {
			delete(m.mediaFailed, prefix+":thumb:"+msg.Media.ThumbFileKey)
		}
		if !msg.Peer.IsZero() && m.mediaRuntime != nil {
			key := mediaRuntimeKey(id, msg.Peer, msg.StableKey())
			if st, ok := m.mediaRuntime[key]; ok && !st.Downloading && st.Error != "" {
				delete(m.mediaRuntime, key)
			}
		}
	}
}
