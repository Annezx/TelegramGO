package app

import (
	"context"
	"slices"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// SetViewingArchive switches the sidebar between the main dialog list and Archived Chats.
func (m *AccountManager) SetViewingArchive(on bool) {
	m.post(func() {
		m.State.ViewingArchive.Set(on)
	})
}

// SelectFolder selects the folder tab at index idx and exits Archive view if active.
func (m *AccountManager) SelectFolder(idx int) {
	if idx < 0 {
		idx = 0
	}
	m.post(func() {
		filters := m.State.DialogFilters.Peek()
		if len(filters) == 0 {
			idx = 0
		} else if idx >= len(filters) {
			idx = len(filters) - 1
		}
		m.State.ViewingArchive.Set(false)
		m.State.FolderIndex.Set(idx)
	})
}

// ActiveDialogFilter returns the currently selected DialogFilter from a filter slice and index.
func ActiveDialogFilter(filters []domain.DialogFilter, idx int) domain.DialogFilter {
	if len(filters) == 0 {
		filters = domain.DefaultDialogFilters()
	}
	if idx < 0 || idx >= len(filters) {
		idx = 0
	}
	return filters[idx]
}

// SetDialogArchived moves peer into Archived Chats (folder_id=1) or back to Main (folder_id=0),
// updating local SQLite cache & UI immediately and syncing to MTProto asynchronously.
func (m *AccountManager) SetDialogArchived(peer domain.PeerKey, archived bool) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	if idx < 0 {
		m.mu.Unlock()
		return
	}

	folderID := domain.PeerFolderMain
	if archived {
		folderID = domain.PeerFolderArchive
	}
	dialogs[idx].FolderID = folderID
	if archived {
		dialogs[idx].IsPinned = false
		dialogs[idx].PinnedOrder = 0
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	m.mu.Unlock()

	m.persistAccountUnread(id, totalUnread)
	m.refreshAccountListAsync()

	archivedRemaining := 0
	for _, d := range dialogs {
		if d.IsArchived() {
			archivedRemaining++
		}
	}

	m.post(func() {
		m.State.Dialogs.Set(dialogs)
		if !archived && archivedRemaining == 0 && m.State.ViewingArchive.Peek() {
			m.State.ViewingArchive.Set(false)
		}
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if err := b.SetDialogArchived(ctx, peer, archived); err != nil {
				m.post(func() {
					m.State.StatusBanner.Set("归档操作同步失败: " + err.Error())
				})
			}
		})
	}
}

// ToggleDialogArchive toggles a dialog between Archived Chats and Main chat list.
func (m *AccountManager) ToggleDialogArchive(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}
	m.mu.Lock()
	rt, ok := m.runtimes[m.activeID]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dlg, found := m.findDialogSnapshotLocked(rt, peer)
	m.mu.Unlock()
	if !found {
		return
	}
	m.SetDialogArchived(peer, !dlg.IsArchived())
}

// ToggleDialogPin pins or unpins peer in its current folder.
func (m *AccountManager) ToggleDialogPin(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	if idx < 0 {
		m.mu.Unlock()
		return
	}

	nextPinned := !dialogs[idx].IsPinned
	dialogs[idx].IsPinned = nextPinned
	if nextPinned {
		maxOrder := 0
		for _, d := range dialogs {
			if d.IsPinned && d.FolderID == dialogs[idx].FolderID && d.PinnedOrder > maxOrder {
				maxOrder = d.PinnedOrder
			}
		}
		dialogs[idx].PinnedOrder = maxOrder + 1
	} else {
		dialogs[idx].PinnedOrder = 0
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.Dialogs.Set(dialogs)
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if err := b.ToggleDialogPin(ctx, peer, nextPinned); err != nil {
				m.post(func() {
					m.State.StatusBanner.Set("置顶操作同步失败: " + err.Error())
				})
			}
		})
	}
}

// ToggleDialogMute mutes or unmutes notifications for peer.
func (m *AccountManager) ToggleDialogMute(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	if idx < 0 {
		m.mu.Unlock()
		return
	}

	nextMuted := !dialogs[idx].IsMuted
	dialogs[idx].IsMuted = nextMuted
	_ = rt.Cache.SaveDialogs(dialogs)
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	m.mu.Unlock()

	m.persistAccountUnread(id, totalUnread)
	m.refreshAccountListAsync()
	m.post(func() {
		m.State.Dialogs.Set(dialogs)
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if err := b.SetDialogMuted(ctx, peer, nextMuted); err != nil {
				m.post(func() {
					m.State.StatusBanner.Set("通知设置同步失败: " + err.Error())
				})
			}
		})
	}
}

// ToggleDialogUnread marks a read dialog as unread, or marks an unread dialog completely read.
func (m *AccountManager) ToggleDialogUnread(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	if idx < 0 {
		m.mu.Unlock()
		return
	}

	markAsUnread := !dialogs[idx].IsUnread()
	maxID := dialogs[idx].LastMessageID
	if markAsUnread {
		dialogs[idx].UnreadMark = true
	} else {
		dialogs[idx].UnreadCount = 0
		dialogs[idx].UnreadMark = false
		if maxID > dialogs[idx].ReadInboxMaxID {
			dialogs[idx].ReadInboxMaxID = maxID
		}
	}
	_ = rt.Cache.SaveDialogs(dialogs)
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	m.mu.Unlock()

	m.persistAccountUnread(id, totalUnread)
	m.refreshAccountListAsync()
	m.post(func() {
		m.State.Dialogs.Set(dialogs)
		if !markAsUnread && m.State.ActivePeer.Peek() == peer {
			m.State.UnreadFirstMsgID.Set(0)
		}
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if markAsUnread {
				_ = b.MarkDialogUnread(ctx, peer, true)
			} else {
				_ = b.MarkDialogUnread(ctx, peer, false)
				if maxID > 0 {
					_ = b.MarkRead(ctx, peer, maxID)
				}
			}
		})
	}
}

// MarkAllArchivedRead marks every unread archived dialog as read.
func (m *AccountManager) MarkAllArchivedRead() {
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	type readJob struct {
		peer  domain.PeerKey
		maxID int64
	}
	var jobs []readJob
	for i := range dialogs {
		if dialogs[i].IsArchived() && dialogs[i].IsUnread() {
			jobs = append(jobs, readJob{peer: dialogs[i].Peer, maxID: dialogs[i].LastMessageID})
			dialogs[i].UnreadCount = 0
			dialogs[i].UnreadMark = false
			if dialogs[i].LastMessageID > dialogs[i].ReadInboxMaxID {
				dialogs[i].ReadInboxMaxID = dialogs[i].LastMessageID
			}
		}
	}
	if len(jobs) == 0 {
		m.mu.Unlock()
		return
	}
	_ = rt.Cache.SaveDialogs(dialogs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.Dialogs.Set(dialogs)
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
			defer cancel()
			for _, job := range jobs {
				_ = b.MarkDialogUnread(ctx, job.peer, false)
				if job.maxID > 0 {
					_ = b.MarkRead(ctx, job.peer, job.maxID)
				}
			}
		})
	}
}

// ClearDialogHistory removes cached and remote messages in peer while preserving the dialog row.
func (m *AccountManager) ClearDialogHistory(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	_ = rt.Cache.SaveMessages(peer, nil)
	dialogs := rt.Cache.Dialogs()
	if idx := findDialogIndex(dialogs, peer); idx >= 0 {
		dialogs[idx].LastMessageText = ""
		dialogs[idx].LastMessageID = 0
		dialogs[idx].UnreadCount = 0
		dialogs[idx].UnreadMark = false
		_ = rt.Cache.SaveDialogs(dialogs)
	}
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	m.mu.Unlock()

	m.persistAccountUnread(id, totalUnread)
	m.refreshAccountListAsync()
	m.post(func() {
		m.State.Dialogs.Set(dialogs)
		if m.State.ActivePeer.Peek() == peer {
			m.State.Messages.Set(nil)
			m.State.UnreadFirstMsgID.Set(0)
			m.State.HasMoreHistory.Set(false)
			m.State.HasNewerHistory.Set(false)
		}
	})

	if b != nil {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if err := b.ClearDialogHistory(ctx, peer, false); err != nil {
				m.post(func() {
					m.State.StatusBanner.Set("清空记录同步失败: " + err.Error())
				})
			}
		})
	}
}

// DeleteOrLeaveDialog deletes a direct/basic dialog or leaves a channel/supergroup.
func (m *AccountManager) DeleteOrLeaveDialog(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := findDialogIndex(dialogs, peer)
	if idx < 0 {
		m.mu.Unlock()
		return
	}
	wasArchived := dialogs[idx].IsArchived()
	wasNotJoined := dialogs[idx].NotJoined
	dialogs = slices.Delete(dialogs, idx, idx+1)
	_ = rt.Cache.SaveDialogs(dialogs)
	_ = rt.Cache.SaveMessages(peer, nil)
	_ = rt.Cache.SaveDraft(peer, "")

	var nextPeer domain.PeerKey
	if rt.Cache.LastPeer() == peer {
		for _, d := range dialogs {
			if d.IsArchived() == wasArchived {
				nextPeer = d.Peer
				break
			}
		}
		if nextPeer.IsZero() && len(dialogs) > 0 {
			nextPeer = dialogs[0].Peer
		}
		_ = rt.Cache.SaveLastPeer(nextPeer)
	}
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	m.mu.Unlock()

	m.persistAccountUnread(id, totalUnread)
	m.refreshAccountListAsync()

	archivedRemaining := 0
	for _, d := range dialogs {
		if d.IsArchived() {
			archivedRemaining++
		}
	}

	m.historyMu.Lock()
	wasActivePeer := m.activePeer == peer
	m.historyMu.Unlock()

	if wasActivePeer && nextPeer.IsZero() {
		m.resetHistoryVisit(domain.PeerKey{}, 0, 0, true, false)
	}

	m.post(func() {
		m.State.Dialogs.Set(dialogs)
		if archivedRemaining == 0 && m.State.ViewingArchive.Peek() {
			m.State.ViewingArchive.Set(false)
		}
		if wasActivePeer && nextPeer.IsZero() {
			m.State.ActivePeer.Set(domain.PeerKey{})
			m.State.Messages.Set(nil)
			m.State.UnreadFirstMsgID.Set(0)
		}
	})
	if wasActivePeer && !nextPeer.IsZero() {
		m.SelectPeer(nextPeer)
	}

	if b != nil && !wasNotJoined {
		m.goRun(func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
			defer cancel()
			if err := b.DeleteOrLeaveDialog(ctx, peer, false); err != nil {
				m.post(func() {
					m.State.StatusBanner.Set("删除/退出会话失败: " + err.Error())
				})
			}
		})
	}
}

// OpenDialogInfo selects peer (if not already active) and opens the right-hand chat info drawer.
func (m *AccountManager) OpenDialogInfo(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}
	if m.State.ActivePeer.Peek() != peer {
		m.SelectPeer(peer)
	}
	m.post(func() {
		m.State.ShowInfoDrawer.Set(true)
	})
}

func findDialogIndex(dialogs []domain.Dialog, peer domain.PeerKey) int {
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			return i
		}
	}
	return -1
}

func (m *AccountManager) persistAccountUnread(id domain.AccountID, totalUnread int) {
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		for i := range c.Accounts {
			if c.Accounts[i].ID == id {
				c.Accounts[i].LastUnread = totalUnread
				break
			}
		}
	})
}
