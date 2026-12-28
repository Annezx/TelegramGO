package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const (
	maxFileReferenceRefreshRetries = 3
	maxAutoFloodWait               = 8 * time.Second
	maxAlternateFileSourcesToProbe = 3
)

// floodWaitSleep is a test-overridable hook for sleeping on Telegram FLOOD_WAIT_X responses.
var floodWaitSleep = sleepWithContext

// fileRefRefreshCall deduplicates concurrent FileReference refresh RPCs for the same message.
type fileRefRefreshCall struct {
	done      chan struct{}
	refreshed domain.MediaAttachment
	ok        bool
	err       error
}

// fileRefRefreshError preserves the underlying refresh RPC failure (such as FLOOD_WAIT,
// timeout, or CHANNEL_INVALID) so the UI reports the real cause instead of blaming deletion.
type fileRefRefreshError struct {
	downloadErr error
	refreshErr  error
}

func (e *fileRefRefreshError) Error() string {
	if e.refreshErr != nil {
		return "refresh file reference: " + e.refreshErr.Error()
	}
	if e.downloadErr != nil {
		return e.downloadErr.Error()
	}
	return "FILE_REFERENCE_EXPIRED"
}

func (e *fileRefRefreshError) Unwrap() error {
	if e.refreshErr != nil {
		return e.refreshErr
	}
	return e.downloadErr
}

type mediaLocatorSig struct {
	fileID     int64
	accessHash int64
	dcID       int
	thumbSize  string
	isDoc      bool
	ref        string
}

func locatorSig(m domain.MediaAttachment) mediaLocatorSig {
	return mediaLocatorSig{
		fileID:     m.FileID,
		accessHash: m.AccessHash,
		dcID:       m.DCID,
		thumbSize:  m.ThumbSize,
		isDoc:      m.IsDocument,
		ref:        string(m.FileReference),
	}
}

func isUsableRefreshedLocator(failed, cand domain.MediaAttachment, tried map[mediaLocatorSig]bool) bool {
	if len(cand.FileReference) == 0 && len(failed.FileReference) > 0 && cand.FileID == failed.FileID {
		return false
	}
	sig := locatorSig(cand)
	if sig == locatorSig(failed) {
		return false
	}
	if tried != nil && tried[sig] {
		return false
	}
	return true
}

// isFileReferenceExpiredError reports whether err is a Telegram MTProto 400 FILE_REFERENCE_*
// error (such as FILE_REFERENCE_EXPIRED, FILE_REFERENCE_EMPTY, FILE_REFERENCE_INVALID, or
// FILE_REFERENCE_<N>_EXPIRED) that can be recovered by refetching the parent message.
func isFileReferenceExpiredError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToUpper(err.Error()), "FILE_REFERENCE_")
}

// parseFloodWaitDuration extracts the wait duration from Telegram RPC rate-limit errors
// such as "FLOOD_WAIT_3" or "FLOOD_PREMIUM_WAIT_5".
func parseFloodWaitDuration(err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	upper := strings.ToUpper(err.Error())
	for _, prefix := range []string{"FLOOD_PREMIUM_WAIT_", "FLOOD_WAIT_"} {
		idx := strings.Index(upper, prefix)
		if idx < 0 {
			continue
		}
		rest := upper[idx+len(prefix):]
		n := 0
		digits := 0
		for i := 0; i < len(rest); i++ {
			if rest[i] < '0' || rest[i] > '9' {
				break
			}
			n = n*10 + int(rest[i]-'0')
			digits++
			if digits > 6 {
				break
			}
		}
		if digits > 0 && n > 0 {
			return time.Duration(n) * time.Second, true
		}
	}
	return 0, false
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func formatMediaDownloadError(err error) string {
	if err == nil {
		return ""
	}
	var refErr *fileRefRefreshError
	if errors.As(err, &refErr) && refErr.refreshErr != nil {
		if wait, ok := parseFloodWaitDuration(refErr.refreshErr); ok {
			secs := int(wait.Seconds())
			if secs < 1 {
				secs = 1
			}
			return fmt.Sprintf("刷新文件引用触发限流，请约 %d 秒后点击重试", secs)
		}
		if errors.Is(refErr.refreshErr, context.DeadlineExceeded) {
			return "刷新文件引用超时，请检查网络后点击重试"
		}
		if errors.Is(refErr.refreshErr, context.Canceled) {
			return "刷新文件引用已取消，请点击重试"
		}
		return "刷新文件引用失败（" + refErr.refreshErr.Error() + "），请点击重试"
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
		out.IsDocument = fresh.IsDocument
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

func callGetMessageWithFloodRetry(ctx context.Context, b backend.Backend, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	msg, err := b.GetMessage(ctx, peer, msgID)
	if err != nil {
		if wait, ok := parseFloodWaitDuration(err); ok && wait <= maxAutoFloodWait {
			if serr := floodWaitSleep(ctx, wait+150*time.Millisecond); serr == nil {
				msg, err = b.GetMessage(ctx, peer, msgID)
			}
		}
	}
	return msg, err
}

func callLoadHistoryOffsetWithFloodRetry(ctx context.Context, b backend.Backend, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	hist, err := b.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
	if err != nil {
		if wait, ok := parseFloodWaitDuration(err); ok && wait <= maxAutoFloodWait {
			if serr := floodWaitSleep(ctx, wait+150*time.Millisecond); serr == nil {
				hist, err = b.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
			}
		}
	}
	return hist, err
}

// refreshMessageMediaReference obtains a fresh FileReference for msg using:
//  0. SQLite cache fast paths on attempt 0 (same message + newest alternate message sharing FileID)
//  1. Per-message singleflight deduplication so concurrent media/thumb workers don't stampede RPCs
//  2. GetMessage with automatic FLOOD_WAIT backoff
//  3. LoadHistoryWithOffset(msg.ID+1, 0, 5) fallback whenever GetMessage fails, returns nil, or returns an unchanged ref
//  4. Multi-source FileID refresh via alternate cached messages (per Telegram's official File References spec)
func (m *AccountManager) refreshMessageMediaReference(
	ctx context.Context,
	id domain.AccountID,
	peer domain.PeerKey,
	b backend.Backend,
	msg domain.Message,
	failedMedia domain.MediaAttachment,
	tried map[mediaLocatorSig]bool,
	allowCacheFastPath bool,
) (domain.MediaAttachment, bool, error) {
	if msg.ID <= 0 || peer.IsZero() || b == nil {
		return failedMedia, false, nil
	}

	// Stage 0: Collect alternate FileID sources from SQLite and (on attempt 0) try any fresher cached locator first.
	var altSources []storage.MediaSourceRef
	m.mu.Lock()
	if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
		if allowCacheFastPath {
			cached := latestCachedMediaLocatorLocked(rt, peer, msg.ID, failedMedia)
			if isUsableRefreshedLocator(failedMedia, cached, tried) {
				m.mu.Unlock()
				return cached, true, nil
			}
		}
		if failedMedia.FileID != 0 {
			altSources = rt.Cache.FindMediaSourcesByFileID(failedMedia.FileID, 8)
			if allowCacheFastPath {
				for _, src := range altSources {
					if src.Peer == peer && src.MsgID == msg.ID {
						continue
					}
					cand := mergeRefreshedMediaLocator(failedMedia, src.Media)
					if isUsableRefreshedLocator(failedMedia, cand, tried) {
						m.mu.Unlock()
						m.updateMessageMediaReference(id, peer, msg.ID, cand)
						return cand, true, nil
					}
				}
			}
		}
	}
	m.mu.Unlock()

	// Stage 1: Per-(account, peer, msgID) singleflight so concurrent photo/thumb/stream workers share one refresh.
	sfKey := string(id) + ":" + peer.String() + ":" + int64ToStr(msg.ID)
	var call *fileRefRefreshCall
	for {
		m.refRefreshMu.Lock()
		if m.refRefreshInFlight == nil {
			m.refRefreshInFlight = make(map[string]*fileRefRefreshCall)
		}
		existing, busy := m.refRefreshInFlight[sfKey]
		if !busy {
			call = &fileRefRefreshCall{done: make(chan struct{})}
			m.refRefreshInFlight[sfKey] = call
			m.refRefreshMu.Unlock()
			break
		}
		m.refRefreshMu.Unlock()

		select {
		case <-existing.done:
			if existing.ok {
				cand := mergeRefreshedMediaLocator(failedMedia, existing.refreshed)
				if isUsableRefreshedLocator(failedMedia, cand, tried) {
					return cand, true, nil
				}
				// Shared call returned a locator we already tried; loop to acquire a fresh refresh round.
				continue
			}
			return failedMedia, false, existing.err
		case <-ctx.Done():
			return failedMedia, false, ctx.Err()
		}
	}

	refreshed, ok, refErr := m.executeMessageMediaRefresh(ctx, id, peer, b, msg, failedMedia, tried, altSources)

	call.refreshed = refreshed
	call.ok = ok
	call.err = refErr
	close(call.done)

	m.refRefreshMu.Lock()
	if m.refRefreshInFlight[sfKey] == call {
		delete(m.refRefreshInFlight, sfKey)
	}
	m.refRefreshMu.Unlock()

	return refreshed, ok, refErr
}

func (m *AccountManager) executeMessageMediaRefresh(
	ctx context.Context,
	id domain.AccountID,
	peer domain.PeerKey,
	b backend.Backend,
	msg domain.Message,
	failedMedia domain.MediaAttachment,
	tried map[mediaLocatorSig]bool,
	altSources []storage.MediaSourceRef,
) (domain.MediaAttachment, bool, error) {
	refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var (
		lastErr          error
		serverSawMessage bool
	)

	// Stage 2: Direct GetMessage lookup (channels.getMessages / messages.getMessages).
	freshMsg, err := callGetMessageWithFloodRetry(refreshCtx, b, peer, msg.ID)
	if err != nil {
		lastErr = err
	} else if freshMsg != nil && freshMsg.Media != nil {
		serverSawMessage = true
		cand := mergeRefreshedMediaLocator(failedMedia, *freshMsg.Media)
		if isUsableRefreshedLocator(failedMedia, cand, tried) {
			m.updateMessageMediaReference(id, peer, msg.ID, cand)
			return cand, true, nil
		}
	}

	// Stage 3: Reliable history window fallback around msg.ID (id < msg.ID + 1 => id <= msg.ID).
	// Always executed when GetMessage errored, returned nil, OR returned an unchanged/already-tried locator.
	hist, herr := callLoadHistoryOffsetWithFloodRetry(refreshCtx, b, peer, msg.ID+1, 0, 5)
	foundInHist := false
	if herr != nil {
		if lastErr == nil {
			lastErr = herr
		}
	} else {
		for _, hm := range hist {
			if hm.ID != msg.ID || hm.Media == nil {
				continue
			}
			foundInHist = true
			serverSawMessage = true
			cand := mergeRefreshedMediaLocator(failedMedia, *hm.Media)
			if isUsableRefreshedLocator(failedMedia, cand, tried) {
				m.updateMessageMediaReference(id, peer, msg.ID, cand)
				return cand, true, nil
			}
			break
		}
	}
	if !foundInHist && herr == nil && refreshCtx.Err() == nil {
		// Secondary history fallback for backends or edge windows that only match negative addOffset.
		if hist2, herr2 := callLoadHistoryOffsetWithFloodRetry(refreshCtx, b, peer, msg.ID, -1, 5); herr2 == nil {
			for _, hm := range hist2 {
				if hm.ID != msg.ID || hm.Media == nil {
					continue
				}
				serverSawMessage = true
				cand := mergeRefreshedMediaLocator(failedMedia, *hm.Media)
				if isUsableRefreshedLocator(failedMedia, cand, tried) {
					m.updateMessageMediaReference(id, peer, msg.ID, cand)
					return cand, true, nil
				}
				break
			}
		}
	}

	// Stage 4: Multi-source FileID recovery (Telegram FileId -> []FileSource spec).
	// If another message in the same or another chat references the exact same FileID (forwarded/reposted/bot media),
	// refresh that source message to obtain a fresh FileReference for this file.
	if failedMedia.FileID != 0 && len(altSources) > 0 && refreshCtx.Err() == nil {
		probed := 0
		for _, src := range altSources {
			if src.Peer == peer && src.MsgID == msg.ID {
				continue
			}
			if probed >= maxAlternateFileSourcesToProbe || refreshCtx.Err() != nil {
				break
			}
			probed++
			altMsg, aerr := callGetMessageWithFloodRetry(refreshCtx, b, src.Peer, src.MsgID)
			if aerr != nil || altMsg == nil || altMsg.Media == nil {
				continue
			}
			if altMsg.Media.FileID != 0 && altMsg.Media.FileID != failedMedia.FileID {
				continue
			}
			cand := mergeRefreshedMediaLocator(failedMedia, *altMsg.Media)
			if isUsableRefreshedLocator(failedMedia, cand, tried) {
				m.updateMessageMediaReference(id, src.Peer, src.MsgID, *altMsg.Media)
				m.updateMessageMediaReference(id, peer, msg.ID, cand)
				return cand, true, nil
			}
		}
	}

	if !serverSawMessage && lastErr != nil {
		return failedMedia, false, lastErr
	}
	return failedMedia, false, nil
}

// downloadMediaWithFileRefRefresh downloads media and transparently refreshes expired Telegram
// FileReferences (400 FILE_REFERENCE_EXPIRED) by refetching the parent message (or alternate FileID sources) and retrying.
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
	tried := make(map[mediaLocatorSig]bool, maxFileReferenceRefreshRetries+1)

	for attempt := 0; attempt <= maxFileReferenceRefreshRetries; attempt++ {
		tried[locatorSig(cur)] = true
		localPath, err := b.DownloadMedia(ctx, cur, destPath, onProgress)
		if err == nil {
			return localPath, cur, nil
		}
		if !isFileReferenceExpiredError(err) || attempt == maxFileReferenceRefreshRetries || ctx.Err() != nil {
			return "", cur, err
		}
		_ = os.Remove(destPath)
		_ = os.Remove(destPath + ".part")

		refreshed, ok, refErr := m.refreshMessageMediaReference(ctx, id, peer, b, msg, cur, tried, attempt == 0)
		if !ok {
			if refErr != nil {
				return "", cur, &fileRefRefreshError{downloadErr: err, refreshErr: refErr}
			}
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
	tried := make(map[mediaLocatorSig]bool, maxFileReferenceRefreshRetries+1)

	for attempt := 0; attempt <= maxFileReferenceRefreshRetries; attempt++ {
		tried[locatorSig(cur)] = true
		thumbPath, err := b.DownloadThumbnail(ctx, cur, destPath)
		if err == nil {
			return thumbPath, cur, nil
		}
		if !isFileReferenceExpiredError(err) || attempt == maxFileReferenceRefreshRetries || ctx.Err() != nil {
			return "", cur, err
		}
		_ = os.Remove(destPath)
		_ = os.Remove(destPath + ".part")

		refreshed, ok, refErr := m.refreshMessageMediaReference(ctx, id, peer, b, msg, cur, tried, attempt == 0)
		if !ok {
			if refErr != nil {
				return "", cur, &fileRefRefreshError{downloadErr: err, refreshErr: refErr}
			}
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
