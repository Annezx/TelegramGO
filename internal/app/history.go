package app

import (
	"context"
	"slices"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const (
	initialHistoryPageSize = 50
	olderHistoryPageSize   = 40
	newerHistoryPageSize   = 40
	unreadWindowThreshold  = 30
	unreadWindowAfter      = 35
	unreadWindowBefore     = 15
)

// findFirstUnreadMessageID returns the ID of the earliest unread message in chronological msgs,
// using Telegram's readInboxMaxID when available and falling back to trailing unreadCount.
func findFirstUnreadMessageID(msgs []domain.Message, readInboxMaxID int64, unreadCount int) int64 {
	if unreadCount <= 0 || len(msgs) == 0 {
		return 0
	}
	if readInboxMaxID > 0 {
		// Prefer first incoming message strictly newer than ReadInboxMaxID; fall back to any server message > ReadInboxMaxID.
		var fallback int64
		for _, m := range msgs {
			if m.ID <= 0 || m.ID <= readInboxMaxID {
				continue
			}
			if fallback == 0 {
				fallback = m.ID
			}
			if !m.Outgoing {
				return m.ID
			}
		}
		return fallback
	}
	// Fallback when ReadInboxMaxID is unset (0): locate the Nth-from-last incoming message.
	seen := 0
	var target int64
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.ID <= 0 || m.Outgoing {
			continue
		}
		target = m.ID
		seen++
		if seen >= unreadCount {
			return target
		}
	}
	if target > 0 {
		return target
	}
	idx := len(msgs) - unreadCount
	if idx < 0 {
		idx = 0
	}
	return msgs[idx].ID
}

func oldestServerMessageID(msgs []domain.Message) int64 {
	var oldest int64
	for _, m := range msgs {
		if m.ID > 0 && (oldest == 0 || m.ID < oldest) {
			oldest = m.ID
		}
	}
	return oldest
}

func maxServerMessageID(msgs []domain.Message) int64 {
	var newest int64
	for _, m := range msgs {
		if m.ID > newest {
			newest = m.ID
		}
	}
	return newest
}

// mergeChronologicalMessages merges message slices without duplicates, preserving existing
// local media paths when refreshed server payloads arrive, and orders chronologically.
func mergeChronologicalMessages(batches ...[]domain.Message) []domain.Message {
	byServerID := make(map[int64]domain.Message)
	byLocalID := make(map[int64]domain.Message)
	randomSeen := make(map[int64]bool)

	for _, batch := range batches {
		for _, m := range batch {
			if m.ID > 0 {
				if prev, ok := byServerID[m.ID]; ok {
					m = preserveCachedMedia(prev, m)
				}
				byServerID[m.ID] = m
				if m.RandomID != 0 {
					randomSeen[m.RandomID] = true
				}
			} else if m.LocalID != 0 || m.ID < 0 {
				key := m.StableKey()
				byLocalID[key] = m
			}
		}
	}

	out := make([]domain.Message, 0, len(byServerID)+len(byLocalID))
	for _, m := range byServerID {
		out = append(out, m)
	}
	for _, m := range byLocalID {
		if m.RandomID != 0 && randomSeen[m.RandomID] {
			continue
		}
		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b domain.Message) int {
		// Confirmed server messages sort strictly by ascending MTProto message ID.
		if a.ID > 0 && b.ID > 0 {
			switch {
			case a.ID < b.ID:
				return -1
			case a.ID > b.ID:
				return 1
			default:
				return 0
			}
		}
		// Pending local optimistic messages sort after confirmed messages by timestamp.
		if a.ID > 0 && b.ID <= 0 {
			return -1
		}
		if a.ID <= 0 && b.ID > 0 {
			return 1
		}
		if a.Date.Before(b.Date) {
			return -1
		}
		if a.Date.After(b.Date) {
			return 1
		}
		switch {
		case a.StableKey() < b.StableKey():
			return -1
		case a.StableKey() > b.StableKey():
			return 1
		default:
			return 0
		}
	})
	return out
}

func preserveCachedMedia(prev, next domain.Message) domain.Message {
	if next.SenderAvatarLocalPath == "" && prev.SenderAvatarLocalPath != "" &&
		(next.SenderAvatarFileKey == "" || next.SenderAvatarFileKey == prev.SenderAvatarFileKey) {
		next.SenderAvatarLocalPath = prev.SenderAvatarLocalPath
	}
	if prev.Media == nil || next.Media == nil {
		return next
	}
	cp := *next.Media
	if cp.LocalPath == "" && prev.Media.LocalPath != "" &&
		(cp.FileKey == "" || cp.FileKey == prev.Media.FileKey) {
		cp.LocalPath = prev.Media.LocalPath
		cp.Progress = 1
	}
	if cp.SavedPath == "" && prev.Media.SavedPath != "" &&
		(cp.FileKey == "" || cp.FileKey == prev.Media.FileKey) {
		cp.SavedPath = prev.Media.SavedPath
	}
	if cp.ThumbLocalPath == "" && prev.Media.ThumbLocalPath != "" &&
		(cp.ThumbFileKey == "" || cp.ThumbFileKey == prev.Media.ThumbFileKey) {
		cp.ThumbLocalPath = prev.Media.ThumbLocalPath
	}
	next.Media = &cp
	return next
}

func hydrateMediaPathsFromCache(cache *storage.AccountCache, msgs []domain.Message) {
	if cache == nil {
		return
	}
	for i := range msgs {
		if msgs[i].SenderAvatarLocalPath == "" && msgs[i].SenderAvatarFileKey != "" {
			if cachedAvatar, found := cache.LookupMedia(msgs[i].SenderAvatarFileKey); found {
				msgs[i].SenderAvatarLocalPath = cachedAvatar
			}
		}
		if msgs[i].Media == nil {
			continue
		}
		if msgs[i].Media.LocalPath == "" && msgs[i].Media.FileKey != "" {
			if cachedPath, found := cache.LookupMedia(msgs[i].Media.FileKey); found {
				msgs[i].Media.LocalPath = cachedPath
				msgs[i].Media.Progress = 1
			}
		}
		if msgs[i].Media.ThumbLocalPath == "" && msgs[i].Media.ThumbFileKey != "" {
			if cachedThumb, found := cache.LookupMedia(msgs[i].Media.ThumbFileKey); found {
				msgs[i].Media.ThumbLocalPath = cachedThumb
			}
		}
	}
}

func (m *AccountManager) nextScrollReq(peer domain.PeerKey, targetID int64, holdPlace bool) ChatScrollRequest {
	return ChatScrollRequest{
		Seq:       m.scrollReqSeq.Add(1),
		Peer:      peer,
		TargetID:  targetID,
		HoldPlace: holdPlace,
	}
}

// RequestScrollToMessage instructs the chat list to scroll directly to msgID in peer.
func (m *AccountManager) RequestScrollToMessage(peer domain.PeerKey, msgID int64) {
	if peer.IsZero() || msgID <= 0 {
		return
	}
	req := m.nextScrollReq(peer, msgID, false)
	m.post(func() {
		if m.State.ActivePeer.Peek() == peer {
			m.State.ChatScrollReq.Set(req)
		}
	})
}

func (m *AccountManager) resetHistoryVisit(peer domain.PeerKey, readInboxMaxID int64, unreadCount int, positioned bool, hasNewer bool) {
	m.historyMu.Lock()
	m.activePeer = peer
	m.hasNewer = hasNewer
	m.unreadVisitPeer = peer
	m.unreadVisitAnchor = readInboxMaxID
	m.unreadVisitCount = unreadCount
	m.unreadPositioned = positioned
	m.loadingOlderPeer = domain.PeerKey{}
	m.loadingNewerPeer = domain.PeerKey{}
	if m.lastReadSentPeer != peer {
		m.lastReadSentPeer = peer
		m.lastReadSentID = readInboxMaxID
	}
	m.historyMu.Unlock()
}

func (m *AccountManager) setPeerHasNewer(peer domain.PeerKey, hasNewer bool) {
	m.historyMu.Lock()
	if m.activePeer == peer {
		m.hasNewer = hasNewer
	}
	m.historyMu.Unlock()
}

func (m *AccountManager) peerHasNewer(peer domain.PeerKey) bool {
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	return m.activePeer == peer && m.hasNewer
}

func (m *AccountManager) findDialogSnapshotLocked(rt *AccountRuntime, peer domain.PeerKey) (domain.Dialog, bool) {
	if rt == nil || rt.Cache == nil {
		return domain.Dialog{}, false
	}
	for _, d := range rt.Cache.Dialogs() {
		if d.Peer == peer {
			return d, true
		}
	}
	return domain.Dialog{}, false
}

// loadHistoryAsync fetches initial messages for peer, centering around ReadInboxMaxID when
// unread messages extend beyond the latest page, without overwriting contiguous cached history.
func (m *AccountManager) loadHistoryAsync(id domain.AccountID, peer domain.PeerKey) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	dlg, _ := m.findDialogSnapshotLocked(rt, peer)
	m.mu.Unlock()

	m.historyMu.Lock()
	readInboxMaxID := dlg.ReadInboxMaxID
	unreadCount := dlg.UnreadCount
	if m.unreadVisitPeer == peer {
		if m.unreadVisitAnchor > 0 {
			readInboxMaxID = m.unreadVisitAnchor
		}
		if m.unreadVisitCount > unreadCount {
			unreadCount = m.unreadVisitCount
		}
	}
	m.historyMu.Unlock()

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()

		var (
			msgs          []domain.Message
			err           error
			fetchedLatest = true
		)

		if unreadCount > unreadWindowThreshold && readInboxMaxID > 0 {
			msgs, err = b.LoadHistoryWithOffset(ctx, peer, readInboxMaxID, -(unreadWindowAfter + 1), unreadWindowBefore+unreadWindowAfter+1)
			if err == nil && len(msgs) > 0 {
				fetchedLatest = false
			} else {
				msgs, err = b.LoadHistory(ctx, peer, 0, initialHistoryPageSize)
				fetchedLatest = true
			}
		} else {
			msgs, err = b.LoadHistory(ctx, peer, 0, initialHistoryPageSize)
			if err == nil && unreadCount > 0 && readInboxMaxID > 0 && len(msgs) > 0 && oldestServerMessageID(msgs) > readInboxMaxID {
				// Even though unreadCount looked modest, the read anchor is older than the newest page; fetch around it.
				if centered, cerr := b.LoadHistoryWithOffset(ctx, peer, readInboxMaxID, -(unreadWindowAfter + 1), unreadWindowBefore+unreadWindowAfter+1); cerr == nil && len(centered) > 0 {
					msgs = centered
					fetchedLatest = false
				}
			}
		}
		if err != nil {
			return
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		hydrateMediaPathsFromCache(rt.Cache, msgs)

		existing := rt.Cache.Messages(peer)
		minFetched := oldestServerMessageID(msgs)
		maxFetched := maxServerMessageID(msgs)

		var merged []domain.Message
		if fetchedLatest {
			// Preserve previously scrolled-up older cached history whenever it connects contiguously
			// with the fresh latest page, and always keep in-flight optimistic/newer messages.
			existingMax := maxServerMessageID(existing)
			var preserved []domain.Message
			contiguousOlder := minFetched > 0 && existingMax >= minFetched
			for _, ex := range existing {
				if ex.ID < 0 {
					preserved = append(preserved, ex)
				} else if ex.ID > maxFetched {
					preserved = append(preserved, ex)
				} else if contiguousOlder && ex.ID > 0 && ex.ID < minFetched {
					preserved = append(preserved, ex)
				}
			}
			merged = mergeChronologicalMessages(preserved, msgs)
		} else {
			// Centered unread window: merge only overlapping cached messages so there is never an invisible gap.
			existingMin := oldestServerMessageID(existing)
			existingMax := maxServerMessageID(existing)
			overlaps := minFetched > 0 && existingMin > 0 && existingMax >= minFetched && existingMin <= maxFetched
			if overlaps {
				merged = mergeChronologicalMessages(existing, msgs)
			} else {
				merged = mergeChronologicalMessages(msgs)
			}
		}

		_ = rt.Cache.SaveMessages(peer, merged)
		m.clearMediaFailedForMessagesLocked(id, msgs)
		latestDlg, _ := m.findDialogSnapshotLocked(rt, peer)
		lastMsgID := max(dlg.LastMessageID, latestDlg.LastMessageID)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if !stillActive {
			return
		}

		hasNewer := !fetchedLatest && lastMsgID > 0 && maxServerMessageID(merged) < lastMsgID
		hasOlder := len(merged) > 0 && oldestServerMessageID(merged) > 1
		firstUnread := findFirstUnreadMessageID(merged, readInboxMaxID, unreadCount)
		m.setPeerHasNewer(peer, hasNewer)

		var shouldScroll bool
		var scrollTarget int64
		m.historyMu.Lock()
		if m.unreadVisitPeer == peer {
			if firstUnread > 0 && !m.unreadPositioned {
				shouldScroll = true
				scrollTarget = firstUnread
				m.unreadPositioned = true
			} else if firstUnread == 0 && unreadCount == 0 && !m.unreadPositioned {
				shouldScroll = true
				scrollTarget = 0
				m.unreadPositioned = true
			}
		}
		m.historyMu.Unlock()

		var req ChatScrollRequest
		if shouldScroll {
			req = m.nextScrollReq(peer, scrollTarget, false)
		}

		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id || m.State.ActivePeer.Peek() != peer {
				return
			}
			m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, merged))
			m.State.HasMoreHistory.Set(hasOlder)
			m.State.HasNewerHistory.Set(hasNewer)
			if firstUnread > 0 {
				m.State.UnreadFirstMsgID.Set(firstUnread)
			}
			if shouldScroll {
				m.State.ChatScrollReq.Set(req)
			}
		})
		m.syncReplyKeyboard(peer, merged)
		m.prewarmMessageBitmaps(merged)
		m.autoPrefetchSenderAvatars(id, peer, merged)
		m.autoPrefetchMedia(id, peer, merged)
	})
}

func (m *AccountManager) latestCachedMessagesForActivePeer(id domain.AccountID, peer domain.PeerKey, fallback []domain.Message) []domain.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt, ok := m.runtimes[id]; ok && m.activeID == id && rt.Cache != nil {
		msgs := rt.Cache.Messages(peer)
		m.applyMediaRuntimeLocked(id, peer, msgs)
		return msgs
	}
	return fallback
}

// LoadOlderHistory fetches the next older page of messages above the oldest currently loaded message,
// preserving the user's viewport scroll anchor without overwriting cached messages.
func (m *AccountManager) LoadOlderHistory() {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() || !m.State.HasMoreHistory.Peek() {
		return
	}

	oldestID := oldestServerMessageID(m.State.Messages.Peek())
	if oldestID <= 1 {
		m.post(func() {
			if m.State.ActivePeer.Peek() == peer {
				m.State.HasMoreHistory.Set(false)
			}
		})
		return
	}

	m.historyMu.Lock()
	if m.loadingOlderPeer == peer {
		m.historyMu.Unlock()
		return
	}
	m.loadingOlderPeer = peer
	m.historyMu.Unlock()

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		m.clearLoadingOlder(peer)
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		if m.State.ActivePeer.Peek() == peer {
			m.State.LoadingOlderHistory.Set(true)
		}
	})

	m.goRun(func() {
		defer m.clearLoadingOlder(peer)

		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()

		older, err := b.LoadHistory(ctx, peer, oldestID, olderHistoryPageSize)
		if err != nil {
			return
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		hydrateMediaPathsFromCache(rt.Cache, older)

		existing := rt.Cache.Messages(peer)
		existingIDs := make(map[int64]bool, len(existing))
		for _, ex := range existing {
			if ex.ID > 0 {
				existingIDs[ex.ID] = true
			}
		}
		var freshOlder []domain.Message
		for _, om := range older {
			if om.ID > 0 && om.ID < oldestID && !existingIDs[om.ID] {
				freshOlder = append(freshOlder, om)
			}
		}

		if len(freshOlder) == 0 {
			stillActive := m.activeID == id
			m.mu.Unlock()
			if stillActive {
				m.post(func() {
					if m.State.ActivePeer.Peek() == peer {
						m.State.HasMoreHistory.Set(false)
					}
				})
			}
			return
		}

		merged := mergeChronologicalMessages(freshOlder, existing)
		_ = rt.Cache.SaveMessages(peer, merged)
		m.clearMediaFailedForMessagesLocked(id, freshOlder)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if !stillActive {
			return
		}

		stillMore := oldestServerMessageID(merged) > 1
		holdReq := m.nextScrollReq(peer, 0, true)
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id || m.State.ActivePeer.Peek() != peer {
				return
			}
			// Request HoldPlace before updating Messages so FollowEnd never snaps down when prepending.
			m.State.ChatScrollReq.Set(holdReq)
			m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, merged))
			m.State.HasMoreHistory.Set(stillMore)
		})
		m.autoPrefetchSenderAvatars(id, peer, freshOlder)
		m.autoPrefetchMedia(id, peer, freshOlder)
	})
}

func (m *AccountManager) clearLoadingOlder(peer domain.PeerKey) {
	m.historyMu.Lock()
	if m.loadingOlderPeer == peer {
		m.loadingOlderPeer = domain.PeerKey{}
	}
	m.historyMu.Unlock()
	m.post(func() {
		if m.State.ActivePeer.Peek() == peer {
			m.State.LoadingOlderHistory.Set(false)
		}
	})
}

// LoadNewerHistory fetches the next newer page of messages when viewing an older unread window.
func (m *AccountManager) LoadNewerHistory() {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() || !m.State.HasNewerHistory.Peek() {
		return
	}

	newestID := maxServerMessageID(m.State.Messages.Peek())
	if newestID <= 0 {
		return
	}

	m.historyMu.Lock()
	if m.loadingNewerPeer == peer {
		m.historyMu.Unlock()
		return
	}
	m.loadingNewerPeer = peer
	m.historyMu.Unlock()

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		m.clearLoadingNewer(peer)
		return
	}
	b := rt.Backend
	dlg, _ := m.findDialogSnapshotLocked(rt, peer)
	m.mu.Unlock()

	m.post(func() {
		if m.State.ActivePeer.Peek() == peer {
			m.State.LoadingNewerHistory.Set(true)
		}
	})

	m.goRun(func() {
		defer m.clearLoadingNewer(peer)

		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()

		batch, err := b.LoadHistoryWithOffset(ctx, peer, newestID, -(newerHistoryPageSize + 1), newerHistoryPageSize+1)
		if err != nil {
			return
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		hydrateMediaPathsFromCache(rt.Cache, batch)

		var freshNewer []domain.Message
		for _, nm := range batch {
			if nm.ID > newestID {
				freshNewer = append(freshNewer, nm)
			}
		}

		if len(freshNewer) == 0 {
			stillActive := m.activeID == id
			m.mu.Unlock()
			m.setPeerHasNewer(peer, false)
			if stillActive {
				m.post(func() {
					if m.State.ActivePeer.Peek() == peer {
						m.State.HasNewerHistory.Set(false)
					}
				})
			}
			return
		}

		existing := rt.Cache.Messages(peer)
		merged := mergeChronologicalMessages(existing, freshNewer)
		_ = rt.Cache.SaveMessages(peer, merged)
		m.clearMediaFailedForMessagesLocked(id, freshNewer)
		latestDlg, _ := m.findDialogSnapshotLocked(rt, peer)
		lastMsgID := max(dlg.LastMessageID, latestDlg.LastMessageID)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if !stillActive {
			return
		}

		hasNewer := lastMsgID > 0 && maxServerMessageID(merged) < lastMsgID
		m.setPeerHasNewer(peer, hasNewer)
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id || m.State.ActivePeer.Peek() != peer {
				return
			}
			m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, merged))
			m.State.HasNewerHistory.Set(hasNewer)
		})
		m.syncReplyKeyboard(peer, merged)
		m.autoPrefetchSenderAvatars(id, peer, freshNewer)
		m.autoPrefetchMedia(id, peer, freshNewer)
	})
}

func (m *AccountManager) clearLoadingNewer(peer domain.PeerKey) {
	m.historyMu.Lock()
	if m.loadingNewerPeer == peer {
		m.loadingNewerPeer = domain.PeerKey{}
	}
	m.historyMu.Unlock()
	m.post(func() {
		if m.State.ActivePeer.Peek() == peer {
			m.State.LoadingNewerHistory.Set(false)
		}
	})
}

// JumpToLatest scrolls immediately to the newest message in the active conversation,
// fetching the latest page first if currently positioned inside an older unread backlog.
func (m *AccountManager) JumpToLatest() {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}

	if !m.peerHasNewer(peer) {
		maxID := maxServerMessageID(m.State.Messages.Peek())
		req := m.nextScrollReq(peer, 0, false)
		m.post(func() {
			if m.State.ActivePeer.Peek() == peer {
				m.State.ChatScrollReq.Set(req)
			}
		})
		if maxID > 0 {
			m.MarkVisibleRead(peer, maxID, true)
		}
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	b := rt.Backend
	m.mu.Unlock()

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()

		msgs, err := b.LoadHistory(ctx, peer, 0, initialHistoryPageSize)
		if err != nil {
			return
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		hydrateMediaPathsFromCache(rt.Cache, msgs)
		existing := rt.Cache.Messages(peer)
		minFetched := oldestServerMessageID(msgs)
		existingMax := maxServerMessageID(existing)
		var merged []domain.Message
		if minFetched > 0 && existingMax >= minFetched {
			merged = mergeChronologicalMessages(existing, msgs)
		} else {
			merged = mergeChronologicalMessages(msgs)
		}
		_ = rt.Cache.SaveMessages(peer, merged)
		m.clearMediaFailedForMessagesLocked(id, msgs)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if !stillActive {
			return
		}

		maxID := maxServerMessageID(merged)
		hasOlder := len(merged) > 0 && oldestServerMessageID(merged) > 1
		req := m.nextScrollReq(peer, 0, false)
		m.setPeerHasNewer(peer, false)
		m.post(func() {
			if m.State.ActiveAccountID.Peek() != id || m.State.ActivePeer.Peek() != peer {
				return
			}
			m.State.Messages.Set(m.latestCachedMessagesForActivePeer(id, peer, merged))
			m.State.HasNewerHistory.Set(false)
			m.State.HasMoreHistory.Set(hasOlder)
			m.State.ChatScrollReq.Set(req)
		})
		if maxID > 0 {
			m.MarkVisibleRead(peer, maxID, true)
		}
		m.syncReplyKeyboard(peer, merged)
		m.autoPrefetchSenderAvatars(id, peer, merged)
		m.autoPrefetchMedia(id, peer, merged)
	})
}

// MarkVisibleRead updates read progress up to maxVisibleID (and clears remaining unread count
// once the user reaches the bottom with no newer pages pending), deduplicating MarkRead RPCs.
func (m *AccountManager) MarkVisibleRead(peer domain.PeerKey, maxVisibleID int64, atEnd bool) {
	if peer.IsZero() {
		return
	}
	hasNewer := m.peerHasNewer(peer)

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	dialogs := rt.Cache.Dialogs()
	idx := -1
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return
	}

	dlg := dialogs[idx]
	targetID := maxVisibleID
	if atEnd && !hasNewer && dlg.LastMessageID > targetID {
		targetID = dlg.LastMessageID
	}
	if targetID <= dlg.ReadInboxMaxID && !(atEnd && !hasNewer && (dlg.UnreadCount > 0 || dlg.UnreadMark)) {
		m.mu.Unlock()
		return
	}

	prevRead := dlg.ReadInboxMaxID
	if targetID > dlg.ReadInboxMaxID {
		dlg.ReadInboxMaxID = targetID
	}

	if atEnd && !hasNewer {
		dlg.UnreadCount = 0
		dlg.UnreadMark = false
	} else if dlg.UnreadCount > 0 {
		curMsgs := rt.Cache.Messages(peer)
		if !hasNewer {
			remaining := 0
			for _, msg := range curMsgs {
				if msg.ID > dlg.ReadInboxMaxID && !msg.Outgoing {
					remaining++
				}
			}
			if remaining < dlg.UnreadCount {
				dlg.UnreadCount = remaining
			}
		} else {
			newlyRead := 0
			for _, msg := range curMsgs {
				if msg.ID > prevRead && msg.ID <= dlg.ReadInboxMaxID && !msg.Outgoing {
					newlyRead++
				}
			}
			if newlyRead > 0 {
				dlg.UnreadCount = max(1, dlg.UnreadCount-newlyRead)
			}
		}
	}

	dialogs[idx] = dlg
	_ = rt.Cache.SaveDialogs(dialogs)
	totalUnread := sumUnread(dialogs)
	rt.Profile.LastUnread = totalUnread
	b := rt.Backend
	stillActive := m.activeID == id
	m.mu.Unlock()

	if stillActive {
		m.post(func() {
			m.State.Dialogs.Set(dialogs)
		})
	}
	if dlg.UnreadCount == 0 && !dlg.UnreadMark {
		m.clearPeerNotification(id, peer)
	}
	m.refreshAccountListAsync()

	if b != nil && targetID > 0 {
		m.historyMu.Lock()
		shouldSend := m.lastReadSentPeer != peer || targetID > m.lastReadSentID
		if shouldSend {
			m.lastReadSentPeer = peer
			m.lastReadSentID = targetID
		}
		m.historyMu.Unlock()

		if shouldSend {
			m.goRun(func() {
				ctx, cancel := context.WithTimeout(m.rootCtx, 10*time.Second)
				defer cancel()
				_ = b.MarkRead(ctx, peer, targetID)
			})
		}
	}
}
