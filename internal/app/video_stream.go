package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
)

const (
	// streamChunkSize is 256 KiB — divisible by 4 KiB and evenly divides 1 MiB,
	// satisfying Telegram MTProto upload.getFile alignment rules while delivering fast first-frame latency.
	streamChunkSize = 256 * 1024
)

// canStreamVideo reports whether media should use progressive HTTP Range streaming ("边下边播")
// via the native system media framework (Media Foundation / AVFoundation / GStreamer) rather than
// waiting for 100% file completion. Small pure-Go animated formats (WebM stickers/clips, GIF, APNG)
// continue using local full-file decoding.
func canStreamVideo(media domain.MediaAttachment) bool {
	if !media.IsPreviewableVideo() || media.SizeBytes <= 0 {
		return false
	}
	if media.IsWebM() || media.IsVideoSticker() || media.IsTGS() {
		return false
	}
	mimeLower := strings.ToLower(strings.TrimSpace(media.MimeType))
	extLower := strings.ToLower(filepath.Ext(media.FileName))
	if mimeLower == "image/gif" || extLower == ".gif" || extLower == ".apng" || extLower == ".webp" {
		return false
	}
	return true
}

func streamContentType(media domain.MediaAttachment) string {
	m := strings.ToLower(strings.TrimSpace(media.MimeType))
	if strings.HasPrefix(m, "video/") {
		return m
	}
	switch strings.ToLower(filepath.Ext(media.FileName)) {
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".webm":
		return "video/webm"
	default:
		return "video/mp4"
	}
}

func randomStreamToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// videoStreamServer serves progressive, Range-capable video streams over loopback (127.0.0.1:0)
// so MyGo's native GPU video player (video.OpenURL) can play and seek Telegram videos while
// downloading chunks on demand and caching them to disk in the background.
type videoStreamServer struct {
	mu       sync.Mutex
	listener net.Listener
	server   *http.Server
	baseURL  string
	sessions map[string]*videoStreamSession
	closed   bool
}

func newVideoStreamServer() (*videoStreamServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &videoStreamServer{
		listener: ln,
		baseURL:  "http://" + ln.Addr().String(),
		sessions: make(map[string]*videoStreamSession),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/stream/", s.handleStream)
	s.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.server.Serve(ln)
	}()
	return s, nil
}

func (s *videoStreamServer) Register(sess *videoStreamSession) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ""
	}
	s.sessions[sess.token] = sess
	fileName := sanitizeFileName(sess.fileName)
	if fileName == "" {
		fileName = "video.mp4"
	}
	return fmt.Sprintf("%s/stream/%s/%s", s.baseURL, sess.token, url.PathEscape(fileName))
}

func (s *videoStreamServer) Unregister(token string) {
	s.mu.Lock()
	sess, ok := s.sessions[token]
	delete(s.sessions, token)
	s.mu.Unlock()
	if ok && sess != nil {
		sess.Close()
	}
}

func (s *videoStreamServer) CloseAllSessions() {
	s.mu.Lock()
	all := make([]*videoStreamSession, 0, len(s.sessions))
	for k, sess := range s.sessions {
		all = append(all, sess)
		delete(s.sessions, k)
	}
	s.mu.Unlock()
	for _, sess := range all {
		sess.Close()
	}
}

func (s *videoStreamServer) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	all := make([]*videoStreamSession, 0, len(s.sessions))
	for k, sess := range s.sessions {
		all = append(all, sess)
		delete(s.sessions, k)
	}
	srv := s.server
	s.mu.Unlock()

	for _, sess := range all {
		sess.Close()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

func (s *videoStreamServer) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/stream/")
	token, _, _ := strings.Cut(rest, "/")
	if token == "" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	sess := s.sessions[token]
	s.mu.Unlock()
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	sess.ServeHTTP(w, r)
}

type videoStreamSession struct {
	mgr       *AccountManager
	accountID domain.AccountID
	peer      domain.PeerKey
	msg       domain.Message
	b         backend.Backend
	reader    backend.MediaChunkReader

	token       string
	fileKey     string
	fileName    string
	contentType string
	totalSize   int64
	numChunks   int
	partPath    string
	finalPath   string

	ctx    context.Context
	cancel context.CancelFunc

	mu              sync.Mutex
	media           domain.MediaAttachment
	file            *os.File
	downloaded      []bool
	downloadedCount int
	inFlight        map[int]chan struct{}
	prefetchCursor  int
	promoted        bool
	closed          bool
	lastProgressPct int
	prefetchWake    chan struct{}
	wg              sync.WaitGroup
}

func newVideoStreamSession(
	parentCtx context.Context,
	mgr *AccountManager,
	accountID domain.AccountID,
	peer domain.PeerKey,
	msg domain.Message,
	media domain.MediaAttachment,
	b backend.Backend,
	reader backend.MediaChunkReader,
	mediaDir string,
) (*videoStreamSession, error) {
	if media.SizeBytes <= 0 {
		return nil, errors.New("视频大小未知，无法启用边下边播")
	}
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		return nil, err
	}
	fileKey := media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("msg_%d_%s", msg.StableKey(), media.FileName)
	}
	ext := mediaCacheExtension(media)
	if ext == "" {
		ext = ".mp4"
	}
	token := randomStreamToken()
	partPath := filepath.Join(mediaDir, sanitizeFileName(fmt.Sprintf("%s_%s.stream.part", fileKey, token[:8])))
	finalPath := filepath.Join(mediaDir, sanitizeFileName(fileKey+ext))

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}

	numChunks := int((media.SizeBytes + streamChunkSize - 1) / streamChunkSize)
	if numChunks <= 0 {
		numChunks = 1
	}

	fileName := media.FileName
	if fileName == "" {
		fileName = fileKey + ext
	}

	ctx, cancel := context.WithCancel(parentCtx)
	mediaCopy := media
	mediaCopy.FileKey = fileKey
	mediaCopy.FileReference = cloneBytes(media.FileReference)

	sess := &videoStreamSession{
		mgr:          mgr,
		accountID:    accountID,
		peer:         peer,
		msg:          msg,
		b:            b,
		reader:       reader,
		token:        token,
		fileKey:      fileKey,
		fileName:     fileName,
		contentType:  streamContentType(mediaCopy),
		totalSize:    media.SizeBytes,
		numChunks:    numChunks,
		partPath:     partPath,
		finalPath:    finalPath,
		ctx:          ctx,
		cancel:       cancel,
		media:        mediaCopy,
		file:         f,
		downloaded:   make([]bool, numChunks),
		inFlight:     make(map[int]chan struct{}),
		prefetchWake: make(chan struct{}, 1),
	}

	sess.wg.Add(1)
	go sess.backgroundPrefetchLoop()
	return sess, nil
}

func (s *videoStreamSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.cancel()
	s.mu.Unlock()

	s.wg.Wait()

	s.mu.Lock()
	f := s.file
	s.file = nil
	partPath := s.partPath
	s.mu.Unlock()

	if f != nil {
		_ = f.Close()
	}
	if partPath != "" {
		_ = os.Remove(partPath)
	}
}

func (s *videoStreamSession) notifyPrefetchCursor(nextChunk int) {
	s.mu.Lock()
	if nextChunk >= 0 && nextChunk < s.numChunks {
		s.prefetchCursor = nextChunk
	}
	s.mu.Unlock()
	select {
	case s.prefetchWake <- struct{}{}:
	default:
	}
}

func (s *videoStreamSession) nextMissingChunk() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.downloadedCount >= s.numChunks {
		return -1, false
	}
	start := s.prefetchCursor
	if start < 0 || start >= s.numChunks {
		start = 0
	}
	for i := 0; i < s.numChunks; i++ {
		idx := (start + i) % s.numChunks
		if !s.downloaded[idx] {
			s.prefetchCursor = (idx + 1) % s.numChunks
			return idx, true
		}
	}
	return -1, false
}

func (s *videoStreamSession) backgroundPrefetchLoop() {
	defer s.wg.Done()
	for {
		if s.ctx.Err() != nil {
			return
		}
		idx, ok := s.nextMissingChunk()
		if !ok {
			return
		}
		if err := s.ensureChunk(s.ctx, idx); err != nil {
			if s.ctx.Err() != nil {
				return
			}
			// Stop infinite retries and surface a clear message when FileReference refresh failed permanently.
			var refErr *fileRefRefreshError
			if errors.As(err, &refErr) || isFileReferenceExpiredError(err) {
				errMsg := formatMediaDownloadError(err)
				s.mgr.updateMessageMediaProgress(s.accountID, s.peer, s.msg.StableKey(), 0, "", false, errMsg)
				s.mgr.post(func() {
					if s.mgr.State.LightboxOpen.Peek() && s.mgr.State.LightboxMsgKey.Peek() == s.msg.StableKey() &&
						s.mgr.State.LightboxPath.Peek() == "" {
						s.mgr.State.LightboxStreamURL.Set("")
						s.mgr.State.LightboxDownloading.Set(false)
						s.mgr.State.LightboxError.Set(errMsg)
					}
				})
				return
			}
			// Back off briefly before retrying a transient network error in background pre-buffering.
			timer := time.NewTimer(600 * time.Millisecond)
			select {
			case <-timer.C:
			case <-s.prefetchWake:
				timer.Stop()
			case <-s.ctx.Done():
				timer.Stop()
				return
			}
		}
	}
}

func (s *videoStreamSession) ensureChunk(waitCtx context.Context, idx int) error {
	if idx < 0 || idx >= s.numChunks {
		return io.EOF
	}
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return context.Canceled
		}
		if s.downloaded[idx] {
			s.mu.Unlock()
			return nil
		}
		if ch, busy := s.inFlight[idx]; busy {
			s.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-waitCtx.Done():
				return waitCtx.Err()
			case <-s.ctx.Done():
				return s.ctx.Err()
			}
		}
		doneCh := make(chan struct{})
		s.inFlight[idx] = doneCh
		curMedia := s.media
		curMedia.FileReference = cloneBytes(curMedia.FileReference)
		s.mu.Unlock()

		fetchErr := s.fetchAndStoreChunk(idx, curMedia)

		s.mu.Lock()
		delete(s.inFlight, idx)
		close(doneCh)
		s.mu.Unlock()

		return fetchErr
	}
}

func (s *videoStreamSession) fetchAndStoreChunk(idx int, curMedia domain.MediaAttachment) error {
	offset := int64(idx) * streamChunkSize
	wantLen := int(min(int64(streamChunkSize), s.totalSize-offset))
	if wantLen <= 0 {
		return nil
	}

	var (
		data []byte
		err  error
	)
	tried := make(map[mediaLocatorSig]bool, maxFileReferenceRefreshRetries+1)
	for attempt := 0; attempt <= maxFileReferenceRefreshRetries; attempt++ {
		tried[locatorSig(curMedia)] = true
		fetchCtx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
		data, err = s.reader.ReadMediaChunk(fetchCtx, curMedia, offset, streamChunkSize)
		cancel()
		if err == nil {
			break
		}
		if !isFileReferenceExpiredError(err) || attempt == maxFileReferenceRefreshRetries || s.ctx.Err() != nil {
			return err
		}
		refreshed, ok, refErr := s.mgr.refreshMessageMediaReference(s.ctx, s.accountID, s.peer, s.b, s.msg, curMedia, tried, attempt == 0)
		if !ok {
			if refErr != nil {
				return &fileRefRefreshError{downloadErr: err, refreshErr: refErr}
			}
			return err
		}
		curMedia = refreshed
		s.mu.Lock()
		s.media = mergeRefreshedMediaLocator(s.media, refreshed)
		s.mu.Unlock()
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return io.ErrUnexpectedEOF
	}
	if len(data) > wantLen {
		data = data[:wantLen]
	}

	s.mu.Lock()
	if s.closed || s.file == nil {
		s.mu.Unlock()
		return context.Canceled
	}
	if _, werr := s.file.WriteAt(data, offset); werr != nil {
		s.mu.Unlock()
		return werr
	}
	shouldPromote := false
	var progress float64
	shouldReport := false
	if !s.downloaded[idx] {
		s.downloaded[idx] = true
		s.downloadedCount++
		progress = float64(s.downloadedCount) / float64(s.numChunks)
		pct := int(progress * 100)
		if pct > s.lastProgressPct || s.downloadedCount == s.numChunks {
			s.lastProgressPct = pct
			shouldReport = true
		}
		if s.downloadedCount == s.numChunks && !s.promoted {
			s.promoted = true
			shouldPromote = true
		}
	}
	s.mu.Unlock()

	if shouldPromote {
		s.promoteToCache()
		return nil
	}
	if shouldReport {
		s.mgr.updateMessageMediaProgress(s.accountID, s.peer, s.msg.StableKey(), progress, "", true, "")
	}
	return nil
}

// promoteToCache copies the completed stream backing file atomically into the account's SQLite LRU
// cache while keeping s.file open for any active Media Foundation / AVFoundation / GStreamer reader
// (preventing Windows ERROR_SHARING_VIOLATION and uninterrupted playback at 100% completion).
func (s *videoStreamSession) promoteToCache() {
	s.mu.Lock()
	f := s.file
	if s.closed || f == nil {
		s.mu.Unlock()
		return
	}
	finalPath := s.finalPath
	totalSize := s.totalSize
	fileKey := s.fileKey
	mimeType := s.contentType
	mediaCopy := s.media
	s.mu.Unlock()

	tmpPath := finalPath + ".promote.tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	buf := make([]byte, streamChunkSize)
	var written int64
	for written < totalSize {
		if s.ctx.Err() != nil {
			_ = out.Close()
			_ = os.Remove(tmpPath)
			return
		}
		n := int(min(int64(len(buf)), totalSize-written))
		rn, rerr := f.ReadAt(buf[:n], written)
		if rn > 0 {
			if _, werr := out.Write(buf[:rn]); werr != nil {
				_ = out.Close()
				_ = os.Remove(tmpPath)
				return
			}
			written += int64(rn)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) && written >= totalSize {
				break
			}
			_ = out.Close()
			_ = os.Remove(tmpPath)
			return
		}
	}
	if cerr := out.Close(); cerr != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if rerr := os.Rename(tmpPath, finalPath); rerr != nil {
		_ = os.Remove(tmpPath)
		return
	}

	s.mgr.mu.Lock()
	if rt, ok := s.mgr.runtimes[s.accountID]; ok && rt.Cache != nil {
		_ = rt.Cache.PutMedia(fileKey, finalPath, mimeType, written)
		_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
	}
	s.mgr.mu.Unlock()

	s.mgr.updateMessageMediaProgress(s.accountID, s.peer, s.msg.StableKey(), 1, finalPath, false, "")

	if needsThumbUpgrade(mediaCopy) {
		cp := s.msg
		mCopy := mediaCopy
		mCopy.LocalPath = finalPath
		cp.Media = &mCopy
		s.mgr.downloadThumbnailToCache(s.accountID, s.peer, cp, false)
	}
}

func (s *videoStreamSession) readRangeBytes(ctx context.Context, offset int64, buf []byte) (int, error) {
	if offset >= s.totalSize {
		return 0, io.EOF
	}
	chunkIdx := int(offset / streamChunkSize)
	if err := s.ensureChunk(ctx, chunkIdx); err != nil {
		return 0, err
	}
	s.notifyPrefetchCursor(chunkIdx + 1)

	chunkEnd := min(int64(chunkIdx+1)*streamChunkSize, s.totalSize)
	toRead := int(min(int64(len(buf)), chunkEnd-offset))

	s.mu.Lock()
	f := s.file
	closed := s.closed
	s.mu.Unlock()
	if closed || f == nil {
		return 0, context.Canceled
	}
	return f.ReadAt(buf[:toRead], offset)
}

func (s *videoStreamSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()

	w.Header().Set("Content-Type", s.contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")

	start := int64(0)
	end := s.totalSize - 1
	status := http.StatusOK

	if rangeHeader := strings.TrimSpace(r.Header.Get("Range")); rangeHeader != "" {
		rs, re, ok := parseSingleByteRange(rangeHeader, s.totalSize)
		if !ok {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", s.totalSize))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		start, end = rs, re
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, s.totalSize))
	}

	contentLen := end - start + 1
	w.Header().Set("Content-Length", strconv.FormatInt(contentLen, 10))
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}

	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 64*1024)
	pos := start
	for pos <= end {
		want := int(min(int64(len(buf)), end-pos+1))
		n, err := s.readRangeBytes(r.Context(), pos, buf[:want])
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			pos += int64(n)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}

// parseSingleByteRange parses an RFC 9110 Range header ("bytes=start-end", "bytes=start-", or "bytes=-suffix").
func parseSingleByteRange(header string, totalSize int64) (int64, int64, bool) {
	if totalSize <= 0 || !strings.HasPrefix(strings.ToLower(header), "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(header[len("bytes="):])
	// If multiple ranges are requested, serve the first range cleanly.
	if comma := strings.IndexByte(spec, ','); comma >= 0 {
		spec = strings.TrimSpace(spec[:comma])
	}
	dash := strings.IndexByte(spec, '-')
	if dash < 0 {
		return 0, 0, false
	}
	left := strings.TrimSpace(spec[:dash])
	right := strings.TrimSpace(spec[dash+1:])

	if left == "" {
		// Suffix byte range: bytes=-N
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix >= totalSize {
			return 0, totalSize - 1, true
		}
		return totalSize - suffix, totalSize - 1, true
	}

	start, err := strconv.ParseInt(left, 10, 64)
	if err != nil || start < 0 || start >= totalSize {
		return 0, 0, false
	}
	if right == "" {
		return start, totalSize - 1, true
	}
	end, err := strconv.ParseInt(right, 10, 64)
	if err != nil || end < start {
		return 0, 0, false
	}
	if end >= totalSize {
		end = totalSize - 1
	}
	return start, end, true
}

func (m *AccountManager) ensureStreamServer() (*videoStreamServer, error) {
	m.streamMu.Lock()
	defer m.streamMu.Unlock()
	if m.streamSrv != nil {
		return m.streamSrv, nil
	}
	srv, err := newVideoStreamServer()
	if err != nil {
		return nil, err
	}
	m.streamSrv = srv
	return srv, nil
}

func (m *AccountManager) startVideoStream(id domain.AccountID, peer domain.PeerKey, msg domain.Message, media domain.MediaAttachment) (string, bool) {
	if !canStreamVideo(media) || peer.IsZero() {
		return "", false
	}

	m.mu.Lock()
	if id == "" {
		id = m.activeID
	}
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil || m.activeID != id {
		m.mu.Unlock()
		return "", false
	}
	reader, ok := rt.Backend.(backend.MediaChunkReader)
	if !ok {
		m.mu.Unlock()
		return "", false
	}
	b := rt.Backend
	mediaDir := rt.Cache.MediaDir()
	mediaCopy := latestCachedMediaLocatorLocked(rt, peer, msg.ID, media)
	m.mu.Unlock()

	srv, err := m.ensureStreamServer()
	if err != nil {
		return "", false
	}

	m.stopActiveVideoStream()

	sess, err := newVideoStreamSession(m.rootCtx, m, id, peer, msg, mediaCopy, b, reader, mediaDir)
	if err != nil {
		return "", false
	}
	streamURL := srv.Register(sess)
	if streamURL == "" {
		sess.Close()
		return "", false
	}

	m.streamMu.Lock()
	m.activeStreamToken = sess.token
	m.streamMu.Unlock()

	return streamURL, true
}

func (m *AccountManager) stopActiveVideoStream() {
	m.streamMu.Lock()
	srv := m.streamSrv
	tok := m.activeStreamToken
	m.activeStreamToken = ""
	m.streamMu.Unlock()
	if srv != nil && tok != "" {
		srv.Unregister(tok)
	}
}

func (m *AccountManager) closeVideoStreamServer() {
	m.streamMu.Lock()
	srv := m.streamSrv
	m.streamSrv = nil
	m.activeStreamToken = ""
	m.streamMu.Unlock()
	if srv != nil {
		srv.Close()
	}
}
