package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

const (
	notificationIDPrefix   = "tgmsg:"
	testNotificationID     = "tgtest"
	maxNotificationBodyLen = 180
	maxNotificationImgSize = 2 * 1024 * 1024
)

// ErrNotificationsDenied indicates the host OS refused to display desktop notifications.
var ErrNotificationsDenied = errors.New("notifications permission denied")

// SystemNotification describes a native OS desktop notification to present to the user.
type SystemNotification struct {
	ID         string
	Group      string
	AccountID  domain.AccountID
	Peer       domain.PeerKey
	MessageID  int64
	Title      string
	Subtitle   string
	Body       string
	Silent     bool
	Image      []byte
	SenderID   string
	SenderName string
}

// NotificationService abstracts native OS desktop notifications and dock/taskbar badge updates
// so AccountManager stays decoupled from MyGo's main loop in headless tests.
type NotificationService interface {
	Supported() bool
	Notify(ctx context.Context, n SystemNotification) error
	Remove(id string)
	ClearAll()
	SetBadgeCount(count int)
}

type notificationPeerKey struct {
	AccountID domain.AccountID
	Peer      domain.PeerKey
}

type notificationTarget struct {
	AccountID domain.AccountID
	Peer      domain.PeerKey
	MessageID int64
}

// SetNotificationService connects the native OS notification backend (or a test double)
// and immediately synchronizes the initial dock/taskbar unread badge count.
func (m *AccountManager) SetNotificationService(svc NotificationService) {
	m.notifMu.Lock()
	m.notifier = svc
	m.lastBadgeCount = -1
	m.notifMu.Unlock()
	m.syncBadgeCount()
}

// NotificationsSupported reports whether the connected notification service can show desktop notifications.
func (m *AccountManager) NotificationsSupported() bool {
	m.notifMu.Lock()
	svc := m.notifier
	m.notifMu.Unlock()
	return svc != nil && svc.Supported()
}

// SetWindowForeground records whether the main window is currently visible, non-minimized, and focused.
// Incoming messages for the actively viewed chat suppress desktop notifications while in the foreground;
// regaining focus also clears any pending notification for the active conversation.
func (m *AccountManager) SetWindowForeground(foreground bool) {
	m.windowForeground.Store(foreground)
	if !foreground {
		return
	}
	m.mu.Lock()
	activeID := m.activeID
	m.mu.Unlock()
	m.historyMu.Lock()
	activePeer := m.activePeer
	m.historyMu.Unlock()
	if activeID != "" && !activePeer.IsZero() {
		m.clearPeerNotification(activeID, activePeer)
	}
}

// PersistNotificationsEnabled saves the master desktop notification switch to accounts.json.
func (m *AccountManager) PersistNotificationsEnabled(enabled bool) {
	m.notifEnabled.Store(enabled)
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.NotificationsEnabled = enabled
	})
	if !enabled {
		m.clearAllNotifications()
	}
}

// SetNotificationsEnabled updates the master notification switch and persists it to disk.
func (m *AccountManager) SetNotificationsEnabled(enabled bool) {
	m.PersistNotificationsEnabled(enabled)
	m.post(func() {
		m.State.NotificationsEnabled.Set(enabled)
	})
}

// PersistNotificationPreview saves whether notification banners display message content previews.
func (m *AccountManager) PersistNotificationPreview(enabled bool) {
	m.notifPreview.Store(enabled)
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.NotificationPreview = enabled
	})
}

// SetNotificationPreview updates the notification preview switch and persists it to disk.
func (m *AccountManager) SetNotificationPreview(enabled bool) {
	m.PersistNotificationPreview(enabled)
	m.post(func() {
		m.State.NotificationPreview.Set(enabled)
	})
}

// PersistNotificationSound saves whether incoming message notifications play an OS sound.
func (m *AccountManager) PersistNotificationSound(enabled bool) {
	m.notifSound.Store(enabled)
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.NotificationSound = enabled
	})
}

// SetNotificationSound updates the notification sound switch and persists it to disk.
func (m *AccountManager) SetNotificationSound(enabled bool) {
	m.PersistNotificationSound(enabled)
	m.post(func() {
		m.State.NotificationSound.Set(enabled)
	})
}

// PersistNotificationBadge saves whether the OS taskbar/dock icon displays the unread count badge.
func (m *AccountManager) PersistNotificationBadge(enabled bool) {
	m.notifBadge.Store(enabled)
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.NotificationBadge = enabled
	})
	m.syncBadgeCount()
}

// SetNotificationBadge updates the unread badge toggle, persists it, and updates the OS badge immediately.
func (m *AccountManager) SetNotificationBadge(enabled bool) {
	m.PersistNotificationBadge(enabled)
	m.post(func() {
		m.State.NotificationBadge.Set(enabled)
	})
}

// SendTestNotification dispatches a test OS notification so users can verify system permissions and sound.
func (m *AccountManager) SendTestNotification() {
	m.notifMu.Lock()
	svc := m.notifier
	m.notifMu.Unlock()
	if svc == nil || !svc.Supported() {
		m.post(func() {
			m.State.NotificationStatus.Set("当前运行环境暂不支持系统消息通知")
		})
		return
	}
	note := SystemNotification{
		ID:     testNotificationID,
		Group:  testNotificationID,
		Title:  "TelegramGO",
		Body:   "系统消息通知已就绪，收到新消息时会在这里提醒你",
		Silent: !m.notifSound.Load(),
	}
	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		err := svc.Notify(ctx, note)
		m.post(func() {
			switch {
			case err == nil:
				m.State.NotificationStatus.Set("已发送测试通知，若未弹出请检查系统通知权限或勿扰模式")
			case errors.Is(err, ErrNotificationsDenied):
				m.State.NotificationStatus.Set("系统已拒绝 TelegramGO 发送通知，请在系统设置中允许通知权限")
			default:
				m.State.NotificationStatus.Set("发送测试通知失败：" + err.Error())
			}
		})
	})
}

// HandleNotificationClick activates the main window and navigates directly to the conversation
// associated with the clicked desktop notification ID.
func (m *AccountManager) HandleNotificationClick(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}

	m.notifMu.Lock()
	svc := m.notifier
	target, ok := m.notifTargets[id]
	delete(m.notifTargets, id)
	m.notifMu.Unlock()

	if svc != nil {
		svc.Remove(id)
	}
	m.RestoreFromTray()

	if id == testNotificationID {
		return
	}
	if !ok {
		parsedAcc, parsedPeer, parsedOK := parseNotificationID(id)
		if !parsedOK {
			return
		}
		target = notificationTarget{AccountID: parsedAcc, Peer: parsedPeer}
	}
	if target.AccountID == "" || target.Peer.IsZero() {
		return
	}

	m.post(func() {
		m.State.ShowSettings.Set(false)
	})
	m.SetSidebarTab(domain.SidebarTabChats)

	m.mu.Lock()
	rt, exists := m.runtimes[target.AccountID]
	if !exists || rt == nil {
		m.mu.Unlock()
		return
	}
	needSwitch := m.activeID != target.AccountID
	var archived bool
	if rt.Cache != nil {
		if dlg, found := m.findDialogSnapshotLocked(rt, target.Peer); found {
			archived = dlg.IsArchived()
		}
		if needSwitch {
			_ = rt.Cache.SaveLastPeer(target.Peer)
		}
	}
	m.mu.Unlock()

	if needSwitch {
		m.SwitchAccount(target.AccountID)
		if archived {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == target.AccountID {
					m.State.ViewingArchive.Set(true)
				}
			})
		}
		return
	}

	m.post(func() {
		if m.State.ActiveAccountID.Peek() == target.AccountID {
			m.State.ViewingArchive.Set(archived)
		}
	})
	m.SelectPeer(target.Peer)
}

func (m *AccountManager) maybeNotifyIncomingMessage(
	accountID domain.AccountID,
	isActive bool,
	viewingOlderWindow bool,
	msg domain.Message,
	dlg domain.Dialog,
	hasDlg bool,
	accountName string,
	multiAccount bool,
	avatarPath string,
) {
	if msg.Outgoing || !m.notifEnabled.Load() {
		return
	}
	if hasDlg && (dlg.IsMuted || dlg.IsArchived()) {
		return
	}

	m.historyMu.Lock()
	curActivePeer := m.activePeer
	m.historyMu.Unlock()
	if isActive && m.windowForeground.Load() && curActivePeer == msg.Peer && !viewingOlderWindow {
		return
	}

	m.notifMu.Lock()
	svc := m.notifier
	if svc == nil || !svc.Supported() {
		m.notifMu.Unlock()
		return
	}
	peerKey := notificationPeerKey{AccountID: accountID, Peer: msg.Peer}
	if msg.ID > 0 && msg.ID <= m.lastNotifiedMsgID[peerKey] {
		m.notifMu.Unlock()
		return
	}
	if msg.ID > 0 {
		m.lastNotifiedMsgID[peerKey] = msg.ID
	}
	notifID := formatNotificationID(accountID, msg.Peer)
	m.notifTargets[notifID] = notificationTarget{
		AccountID: accountID,
		Peer:      msg.Peer,
		MessageID: msg.ID,
	}
	m.notifMu.Unlock()

	note := buildSystemNotification(
		notifID,
		accountID,
		isActive,
		msg,
		dlg,
		hasDlg,
		accountName,
		multiAccount,
		m.notifPreview.Load(),
		m.notifSound.Load(),
	)

	m.goRun(func() {
		if avatarPath != "" {
			note.Image = readNotificationAvatarBytes(avatarPath)
		}
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		_ = svc.Notify(ctx, note)
	})
}

func buildSystemNotification(
	notifID string,
	accountID domain.AccountID,
	isActive bool,
	msg domain.Message,
	dlg domain.Dialog,
	hasDlg bool,
	accountName string,
	multiAccount bool,
	showPreview bool,
	playSound bool,
) SystemNotification {
	title := ""
	if hasDlg {
		title = strings.TrimSpace(dlg.Title)
	}
	if title == "" {
		title = strings.TrimSpace(msg.SenderName)
	}
	if title == "" {
		title = "TelegramGO"
	}
	if multiAccount && !isActive && strings.TrimSpace(accountName) != "" {
		title = fmt.Sprintf("%s (%s)", title, strings.TrimSpace(accountName))
	}

	isGroup := (hasDlg && dlg.IsGroup()) || (!hasDlg && msg.Peer.Type == domain.PeerChat)
	senderName := strings.TrimSpace(msg.SenderName)

	subtitle := ""
	body := "收到一条新消息"
	if showPreview {
		body = formatNotificationPreviewBody(msg)
		if isGroup && senderName != "" && senderName != title {
			subtitle = senderName
		}
	}

	senderPeer := msg.EffectiveSenderPeer()
	if senderPeer.IsZero() {
		senderPeer = msg.Peer
	}
	if senderName == "" {
		senderName = title
	}

	return SystemNotification{
		ID:         notifID,
		Group:      notifID,
		AccountID:  accountID,
		Peer:       msg.Peer,
		MessageID:  msg.ID,
		Title:      title,
		Subtitle:   subtitle,
		Body:       body,
		Silent:     !playSound || msg.Silent,
		SenderID:   senderPeer.String(),
		SenderName: senderName,
	}
}

func formatNotificationPreviewBody(msg domain.Message) string {
	text := collapseNotificationWhitespace(msg.Text)
	if msg.Media != nil {
		label := mediaSummaryLabel(*msg.Media)
		caption := text
		if caption == "" {
			caption = collapseNotificationWhitespace(msg.Media.Caption)
		}
		if caption != "" && caption != label {
			return truncateRunes(label+" "+caption, maxNotificationBodyLen)
		}
		return truncateRunes(label, maxNotificationBodyLen)
	}
	if text == "" {
		return "收到一条新消息"
	}
	return truncateRunes(text, maxNotificationBodyLen)
}

func collapseNotificationWhitespace(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func (m *AccountManager) resolveNotificationAvatarPathLocked(
	rt *AccountRuntime,
	dlg domain.Dialog,
	hasDlg bool,
	msg domain.Message,
) string {
	if rt == nil || rt.Cache == nil {
		return ""
	}
	tryPath := func(localPath, fileKey string) string {
		if localPath != "" {
			if resolved := rt.Cache.ResolveMediaPath(localPath); resolved != "" {
				return resolved
			}
		}
		if fileKey != "" {
			if cached, ok := rt.Cache.LookupMedia(fileKey); ok && cached != "" {
				return cached
			}
		}
		return ""
	}
	if hasDlg {
		if p := tryPath(dlg.AvatarLocalPath, dlg.AvatarFileKey); p != "" {
			return p
		}
	}
	return tryPath(msg.SenderAvatarLocalPath, msg.SenderAvatarFileKey)
}

func readNotificationAvatarBytes(path string) []byte {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxNotificationImgSize {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	if !isSupportedNotificationImage(raw) {
		return nil
	}
	return raw
}

func isSupportedNotificationImage(raw []byte) bool {
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	jpegMagic := []byte{0xff, 0xd8, 0xff}
	return bytes.HasPrefix(raw, pngMagic) || bytes.HasPrefix(raw, jpegMagic)
}

func (m *AccountManager) clearPeerNotification(accountID domain.AccountID, peer domain.PeerKey) {
	if accountID == "" || peer.IsZero() {
		return
	}
	id := formatNotificationID(accountID, peer)
	m.notifMu.Lock()
	svc := m.notifier
	delete(m.notifTargets, id)
	m.notifMu.Unlock()
	if svc != nil {
		svc.Remove(id)
	}
}

func (m *AccountManager) clearAllNotifications() {
	m.notifMu.Lock()
	svc := m.notifier
	clear(m.notifTargets)
	m.notifMu.Unlock()
	if svc != nil {
		svc.ClearAll()
	}
}

func (m *AccountManager) syncBadgeCount() {
	cfg := m.registry.Snapshot()
	m.mu.Lock()
	total := 0
	for _, acc := range cfg.Accounts {
		unread := acc.LastUnread
		if rt, ok := m.runtimes[acc.ID]; ok {
			unread = rt.Profile.LastUnread
		}
		if unread > 0 {
			total += unread
		}
	}
	m.mu.Unlock()
	m.applyBadgeCount(total)
}

func (m *AccountManager) syncBadgeCountFromAccounts(accounts []domain.AccountProfile) {
	total := 0
	for _, acc := range accounts {
		if acc.LastUnread > 0 {
			total += acc.LastUnread
		}
	}
	m.applyBadgeCount(total)
}

func (m *AccountManager) applyBadgeCount(totalUnread int) {
	if !m.notifBadge.Load() || totalUnread < 0 {
		totalUnread = 0
	}
	m.notifMu.Lock()
	svc := m.notifier
	if svc == nil || m.lastBadgeCount == totalUnread {
		m.notifMu.Unlock()
		return
	}
	m.lastBadgeCount = totalUnread
	m.notifMu.Unlock()

	svc.SetBadgeCount(totalUnread)
}

func formatNotificationID(accountID domain.AccountID, peer domain.PeerKey) string {
	return notificationIDPrefix + string(accountID) + "|" + peer.String()
}

func parseNotificationID(id string) (domain.AccountID, domain.PeerKey, bool) {
	rest, ok := strings.CutPrefix(id, notificationIDPrefix)
	if !ok {
		return "", domain.PeerKey{}, false
	}
	accPart, peerPart, ok := strings.Cut(rest, "|")
	if !ok || accPart == "" || peerPart == "" {
		return "", domain.PeerKey{}, false
	}
	peerTypeStr, peerIDStr, ok := strings.Cut(peerPart, ":")
	if !ok || peerTypeStr == "" || peerIDStr == "" {
		return "", domain.PeerKey{}, false
	}
	peerID, err := strconv.ParseInt(peerIDStr, 10, 64)
	if err != nil || peerID == 0 {
		return "", domain.PeerKey{}, false
	}
	pt := domain.PeerType(peerTypeStr)
	switch pt {
	case domain.PeerUser, domain.PeerChat, domain.PeerChannel:
	default:
		return "", domain.PeerKey{}, false
	}
	return domain.AccountID(accPart), domain.PeerKey{Type: pt, ID: peerID}, true
}
