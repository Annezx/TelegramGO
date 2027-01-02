package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// CacheUsage aggregates local media cache storage usage across all logged-in accounts.
type CacheUsage struct {
	TotalBytes int64
	FileCount  int
	Accounts   int
}

// MeasureCacheUsage scans every registered account's local media cache directory and returns total bytes & file count.
func (m *AccountManager) MeasureCacheUsage() CacheUsage {
	m.mu.Lock()
	openCaches := make(map[domain.AccountID]*storage.AccountCache, len(m.runtimes))
	for id, rt := range m.runtimes {
		if rt != nil && rt.Cache != nil {
			openCaches[id] = rt.Cache
		}
	}
	m.mu.Unlock()

	var usage CacheUsage
	seen := make(map[domain.AccountID]bool, len(openCaches))

	for id, cache := range openCaches {
		seen[id] = true
		st := cache.MediaCacheStats()
		usage.TotalBytes += st.MediaBytes
		usage.FileCount += st.MediaFiles
		usage.Accounts++
	}

	if m.registry != nil {
		for _, acc := range m.registry.Snapshot().Accounts {
			if seen[acc.ID] {
				continue
			}
			seen[acc.ID] = true
			mediaDir := filepath.Join(m.registry.AccountDir(acc.ID), "media")
			b, n := storage.WalkMediaDirStats(mediaDir)
			usage.TotalBytes += b
			usage.FileCount += n
			usage.Accounts++
		}
	}

	return usage
}

// RefreshCacheStats recalculates local cache disk usage asynchronously and updates State.CacheStatsText.
func (m *AccountManager) RefreshCacheStats() {
	m.goRun(func() {
		usage := m.MeasureCacheUsage()
		text := formatCacheUsageText(usage)
		m.post(func() {
			m.State.CacheStatsText.Set(text)
		})
	})
}

// ClearCache safely clears all local media cache files (photos, videos, stream buffers, thumbnails,
// voice notes, avatars) and in-memory bitmap textures across all accounts while strictly preserving
// login sessions (session.enc), accounts.json, window-state.json, drafts, peer AccessHashes, and
// user files saved in the OS Downloads folder.
func (m *AccountManager) ClearCache() {
	if !m.clearingCache.CompareAndSwap(false, true) {
		return
	}

	m.post(func() {
		m.State.ClearingCache.Set(true)
		m.State.SettingsMessage.Set("正在清除本地缓存…")
	})

	m.goRun(func() {
		defer m.clearingCache.Store(false)

		// Stop any active media playback / stream file handles before deleting cached files (critical on Windows).
		m.stopActiveVideoStream()
		m.CloseLightbox()
		m.StopVoicePlayback()

		if m.bitmaps != nil {
			m.bitmaps.Clear()
		}
		m.clearAvatarCache()

		m.mu.Lock()
		openCaches := make(map[domain.AccountID]*storage.AccountCache, len(m.runtimes))
		for id, rt := range m.runtimes {
			if rt != nil && rt.Cache != nil {
				openCaches[id] = rt.Cache
			}
		}
		activeID := m.activeID
		m.mediaFailed = make(map[string]bool)
		m.mediaRuntime = make(map[string]mediaRuntimeStatus)
		m.mediaProgressLast = make(map[string]progressThrottleEntry)
		m.mu.Unlock()

		var (
			totalFreed   int64
			totalRemoved int
			firstErr     error
		)
		seen := make(map[domain.AccountID]bool, len(openCaches))

		for id, cache := range openCaches {
			seen[id] = true
			freed, removed, err := cache.ClearMediaCache()
			totalFreed += freed
			totalRemoved += removed
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}

		if m.registry != nil {
			for _, acc := range m.registry.Snapshot().Accounts {
				if seen[acc.ID] {
					continue
				}
				seen[acc.ID] = true
				accDir := m.registry.AccountDir(acc.ID)
				if _, err := os.Stat(filepath.Join(accDir, "cache.db")); err == nil {
					if tmpCache, oerr := storage.OpenAccountCache(accDir); oerr == nil {
						freed, removed, cerr := tmpCache.ClearMediaCache()
						_ = tmpCache.Close()
						totalFreed += freed
						totalRemoved += removed
						if cerr != nil && firstErr == nil {
							firstErr = cerr
						}
						continue
					}
				}
				freed, removed, cerr := storage.ClearMediaDirFiles(filepath.Join(accDir, "media"))
				totalFreed += freed
				totalRemoved += removed
				if cerr != nil && firstErr == nil {
					firstErr = cerr
				}
			}
		}

		// Reload active account's dialogs and messages from cleared SQLite so the UI drops deleted cache paths,
		// and clear cached AvatarLocalPath on logged-in accounts so they fall back cleanly to initials.
		activePeer := m.State.ActivePeer.Peek()
		var (
			refreshedDialogs []domain.Dialog
			refreshedMsgs    []domain.Message
			hasActiveMsgs    bool
		)
		m.mu.Lock()
		for _, rt := range m.runtimes {
			if rt != nil {
				rt.Profile.AvatarLocalPath = ""
			}
		}
		if m.registry != nil {
			_ = m.registry.Update(func(c *storage.GlobalConfig) {
				for i := range c.Accounts {
					c.Accounts[i].AvatarLocalPath = ""
				}
			})
		}
		if rt, ok := m.runtimes[activeID]; ok && rt != nil && rt.Cache != nil {
			refreshedDialogs = rt.Cache.Dialogs()
			if !activePeer.IsZero() {
				refreshedMsgs = rt.Cache.Messages(activePeer)
				hasActiveMsgs = true
			}
		}
		m.mu.Unlock()

		m.refreshAccountListAsync()

		usage := m.MeasureCacheUsage()
		statsText := formatCacheUsageText(usage)

		var statusMsg string
		switch {
		case totalRemoved == 0 && totalFreed == 0 && firstErr == nil:
			statusMsg = "当前没有可清除的本地缓存"
		case firstErr != nil && totalRemoved > 0:
			statusMsg = fmt.Sprintf("已清除 %s 缓存（%d 个文件），部分占用文件稍后可再清理", formatCacheByteSize(totalFreed), totalRemoved)
		case firstErr != nil:
			statusMsg = "清除缓存失败：" + firstErr.Error()
		default:
			statusMsg = fmt.Sprintf("已清除 %s 本地缓存（共 %d 个文件）", formatCacheByteSize(totalFreed), totalRemoved)
		}

		m.post(func() {
			if refreshedDialogs != nil {
				m.State.Dialogs.Set(refreshedDialogs)
			}
			if hasActiveMsgs {
				m.State.Messages.Set(refreshedMsgs)
			}
			m.State.CacheStatsText.Set(statsText)
			m.State.SettingsMessage.Set(statusMsg)
			m.State.ClearingCache.Set(false)
		})
	})
}

func formatCacheUsageText(u CacheUsage) string {
	if u.TotalBytes <= 0 && u.FileCount <= 0 {
		return "本地媒体缓存：0 B（无缓存文件）"
	}
	return fmt.Sprintf("本地媒体缓存：%s（%d 个文件）", formatCacheByteSize(u.TotalBytes), u.FileCount)
}

func formatCacheByteSize(n int64) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}
