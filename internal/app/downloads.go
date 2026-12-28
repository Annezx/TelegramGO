package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// DefaultDownloadsDir returns the user's real OS Downloads folder (creating it lazily upon save).
func DefaultDownloadsDir() string {
	if dir := strings.TrimSpace(platformDownloadsDir()); dir != "" {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return os.TempDir()
}

// DownloadsDir returns the active Downloads directory (using ManagerOptions.DownloadsDir if configured for tests).
func (m *AccountManager) DownloadsDir() string {
	m.mu.Lock()
	override := m.downloadsDir
	m.mu.Unlock()
	if override != "" {
		return override
	}
	return DefaultDownloadsDir()
}

// DownloadFileToDownloads downloads or saves a message's media file directly into the user's OS Downloads folder
// using the original sanitized filename (with automatic "name (1).ext" collision avoidance).
// Files saved to Downloads are NEVER registered in the internal LRU cache so cache pruning never deletes user files.
func (m *AccountManager) DownloadFileToDownloads(msg domain.Message) {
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

	downloadsDir := m.DownloadsDir()
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		m.showNotice("无法访问下载文件夹：" + err.Error())
		return
	}

	// Fast path: if already downloaded into Downloads and file still exists, notify immediately.
	if msg.Media.SavedPath != "" {
		if info, err := os.Stat(msg.Media.SavedPath); err == nil && !info.IsDir() {
			m.showNotice("文件已位于下载文件夹：" + filepath.Base(msg.Media.SavedPath))
			return
		}
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}

	fileKey := msg.Media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("msg_%d_%s", msg.StableKey(), msg.Media.FileName)
	}
	saveInFlightKey := string(id) + ":save:" + fileKey
	if m.mediaInFlight[saveInFlightKey] {
		m.mu.Unlock()
		return
	}
	m.mediaInFlight[saveInFlightKey] = true

	// Check whether we already have a local copy (either on msg.Media.LocalPath or in SQLite cache).
	existingSrc := ""
	if msg.Media.LocalPath != "" {
		if info, err := os.Stat(msg.Media.LocalPath); err == nil && !info.IsDir() {
			existingSrc = msg.Media.LocalPath
		}
	}
	if existingSrc == "" {
		if cachedPath, found := rt.Cache.LookupMedia(fileKey); found {
			existingSrc = cachedPath
		}
	}

	b := rt.Backend
	mediaCopy := latestCachedMediaLocatorLocked(rt, peer, msg.ID, *msg.Media)
	mediaCopy.FileKey = fileKey
	m.mu.Unlock()

	targetName := sanitizeDownloadFileName(mediaCopy.FileName, mediaCopy)
	setLocalAlso := mediaCopy.Kind == domain.MediaDocument || existingSrc == ""

	// Fast copy path: file is already cached locally -> copy atomically into Downloads immediately.
	if existingSrc != "" {
		m.goRun(func() {
			defer func() {
				m.mu.Lock()
				delete(m.mediaInFlight, saveInFlightKey)
				m.mu.Unlock()
			}()

			// If existingSrc is already inside downloadsDir, record it directly without creating a duplicate.
			if isPathInsideDir(existingSrc, downloadsDir) {
				m.updateMessageSavedPath(id, peer, msg.StableKey(), existingSrc, setLocalAlso)
				m.showNotice("文件已位于下载文件夹：" + filepath.Base(existingSrc))
				return
			}

			destPath := UniqueDownloadPath(downloadsDir, targetName)
			if err := copyFileAtomic(existingSrc, destPath); err != nil {
				m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0, "", false, err.Error())
				m.showNotice("保存到下载文件夹失败：" + err.Error())
				return
			}
			m.updateMessageSavedPath(id, peer, msg.StableKey(), destPath, setLocalAlso)
			m.showNotice("已保存到下载文件夹：" + filepath.Base(destPath))
		})
		return
	}

	if b == nil {
		m.mu.Lock()
		delete(m.mediaInFlight, saveInFlightKey)
		m.mu.Unlock()
		return
	}

	m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0.05, "", true, "")

	m.goRun(func() {
		defer func() {
			m.mu.Lock()
			delete(m.mediaInFlight, saveInFlightKey)
			m.mu.Unlock()
		}()

		partPath := filepath.Join(downloadsDir, fmt.Sprintf(".telegramgo_%d_%d.part", msg.StableKey(), time.Now().UnixNano()))
		ctx, cancel := context.WithTimeout(m.rootCtx, 10*time.Minute)
		defer cancel()

		downloadedPath, _, err := m.downloadMediaWithFileRefRefresh(ctx, id, peer, b, msg, mediaCopy, partPath, func(p float64) {
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), p, "", true, "")
		})
		if err != nil {
			_ = os.Remove(partPath)
			errMsg := formatMediaDownloadError(err)
			m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0, "", false, errMsg)
			m.showNotice("下载失败：" + errMsg)
			return
		}

		finalPath := UniqueDownloadPath(downloadsDir, targetName)
		if downloadedPath != finalPath {
			if rerr := os.Rename(downloadedPath, finalPath); rerr != nil {
				// Cross-device fallback if backend wrote to a different mount.
				if cerr := copyFileAtomic(downloadedPath, finalPath); cerr != nil {
					_ = os.Remove(downloadedPath)
					m.updateMessageMediaProgress(id, peer, msg.StableKey(), 0, "", false, cerr.Error())
					m.showNotice("保存到下载文件夹失败：" + cerr.Error())
					return
				}
				_ = os.Remove(downloadedPath)
			}
		}

		m.updateMessageSavedPath(id, peer, msg.StableKey(), finalPath, true)
		m.showNotice("已保存到下载文件夹：" + filepath.Base(finalPath))
	})
}

// SaveLightboxMediaToDownloads saves the currently open Lightbox image, sticker, or video into the Downloads folder.
func (m *AccountManager) SaveLightboxMediaToDownloads() {
	msgKey := m.State.LightboxMsgKey.Peek()
	if msgKey != 0 {
		for _, msg := range m.State.Messages.Peek() {
			if msg.StableKey() == msgKey && msg.Media != nil {
				m.DownloadFileToDownloads(msg)
				return
			}
		}
	}

	srcPath := m.State.LightboxPath.Peek()
	if srcPath == "" {
		return
	}
	downloadsDir := m.DownloadsDir()
	title := strings.TrimSpace(m.State.LightboxTitle.Peek())
	if title == "" {
		title = filepath.Base(srcPath)
	}
	if filepath.Ext(title) == "" {
		title += filepath.Ext(srcPath)
	}
	fileName := sanitizeDownloadFileName(title, domain.MediaAttachment{FileName: title})

	m.goRun(func() {
		if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
			m.showNotice("无法访问下载文件夹：" + err.Error())
			return
		}
		if isPathInsideDir(srcPath, downloadsDir) {
			m.showNotice("文件已位于下载文件夹：" + filepath.Base(srcPath))
			return
		}
		destPath := UniqueDownloadPath(downloadsDir, fileName)
		if err := copyFileAtomic(srcPath, destPath); err != nil {
			m.showNotice("保存到下载文件夹失败：" + err.Error())
			return
		}
		m.showNotice("已保存到下载文件夹：" + filepath.Base(destPath))
	})
}

// LightboxRevealPath returns the preferred path to open or reveal in the OS file manager
// (preferring the user's Downloads-folder SavedPath when already saved, falling back to LightboxPath).
func (m *AccountManager) LightboxRevealPath() string {
	msgKey := m.State.LightboxMsgKey.Peek()
	if msgKey != 0 {
		for _, msg := range m.State.Messages.Peek() {
			if msg.StableKey() == msgKey && msg.Media != nil && msg.Media.SavedPath != "" {
				if info, err := os.Stat(msg.Media.SavedPath); err == nil && !info.IsDir() {
					return msg.Media.SavedPath
				}
			}
		}
	}
	return m.State.LightboxPath.Peek()
}

func (m *AccountManager) updateMessageSavedPath(id domain.AccountID, peer domain.PeerKey, stableKey int64, savedPath string, setLocalAlso bool) {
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
			msgs[i].Media.SavedPath = savedPath
			msgs[i].Media.Progress = 1
			msgs[i].Media.Downloading = false
			msgs[i].Media.Error = ""
			if setLocalAlso || msgs[i].Media.LocalPath == "" {
				msgs[i].Media.LocalPath = savedPath
			}
			changed = true
			break
		}
	}
	if changed {
		m.setMediaRuntimeLocked(id, peer, stableKey, 1, false, "")
		_ = rt.Cache.SaveMessages(peer, msgs)
	}
	stillActive := m.activeID == id
	m.mu.Unlock()

	if changed && stillActive {
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == id && m.State.ActivePeer.Peek() == peer {
				m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, msgs))
			}
			if m.State.LightboxOpen.Peek() && m.State.LightboxMsgKey.Peek() == stableKey {
				m.State.LightboxDownloading.Set(false)
				m.State.LightboxProgress.Set(1)
				m.State.LightboxError.Set("")
				if m.State.LightboxPath.Peek() == "" {
					m.State.LightboxPath.Set(savedPath)
				}
			}
		})
	}
}

// UniqueDownloadPath returns a non-colliding file path inside dir for fileName
// (e.g. "report.pdf", "report (1).pdf", "report (2).pdf").
func UniqueDownloadPath(dir, fileName string) string {
	candidate := filepath.Join(dir, fileName)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	if stem == "" {
		stem = "file"
	}
	for n := 1; n < 10000; n++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
		if _, err := os.Stat(next); os.IsNotExist(err) {
			return next
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixNano(), ext))
}

func sanitizeDownloadFileName(rawName string, media domain.MediaAttachment) string {
	name := strings.TrimSpace(rawName)
	if name != "" {
		// Normalize backslashes before Base so Windows/POSIX paths from peers cannot escape Downloads.
		name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || strings.ContainsRune(`/\:*?"<>|`, r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Trim(b.String(), " .")
	if clean == "" || clean == "." || clean == ".." {
		idPart := media.FileKey
		if idPart == "" {
			idPart = fmt.Sprintf("telegram_%d", time.Now().Unix())
		}
		clean = sanitizeFileName(idPart)
	}

	ext := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	if ext == "" {
		if inferred := mediaCacheExtension(media); inferred != "" {
			ext = inferred
		}
	}
	// Guard Windows reserved device filenames (CON, PRN, AUX, NUL, COM1-9, LPT1-9).
	if isWindowsReservedStem(stem) {
		stem = "_" + stem
	}
	return stem + ext
}

func isWindowsReservedStem(stem string) bool {
	u := strings.ToUpper(strings.TrimSpace(stem))
	switch u {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func isPathInsideDir(path, dir string) bool {
	absPath, err1 := filepath.Abs(path)
	absDir, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tgpart"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
