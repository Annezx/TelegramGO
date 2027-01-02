package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// AccountRuntime tracks the live connection, cache, and disconnect grace timer for one account.
type AccountRuntime struct {
	Profile         domain.AccountProfile
	Cache           *storage.AccountCache
	Session         storage.SessionStore
	Backend         backend.Backend
	Cancel          context.CancelFunc
	DisconnectTimer *time.Timer
	Connected       bool
	everConnected   bool
	connGen         uint64
}

// ManagerOptions configures AccountManager behavior.
type ManagerOptions struct {
	Registry           *storage.Registry
	Factory            backend.Factory
	Dispatcher         Dispatcher
	DisconnectGrace    time.Duration
	ReconnectDelay     time.Duration
	BotCallbackTimeout time.Duration
	SeedAccounts       []domain.AccountProfile
	MockMode           bool
	AudioBackend       audiocapture.Backend
	DownloadsDir       string
}

// AccountManager coordinates multi-account lifecycle under Active-Only Keep-Alive:
// only the currently active account keeps its MTProto transport alive; inactive accounts
// sleep after a short debounce grace period and catch up seamlessly upon switching back.
type AccountManager struct {
	mu                 sync.Mutex
	registry           *storage.Registry
	factory            backend.Factory
	dispatcher         Dispatcher
	disconnectGrace    time.Duration
	reconnectDelay     time.Duration
	botCallbackTimeout time.Duration
	mockMode           bool
	audioBackend       audiocapture.Backend
	downloadsDir       string

	State *RootState

	runtimes            map[domain.AccountID]*AccountRuntime
	activeID            domain.AccountID
	pendingAuth         *pendingAuthSession
	windowCtrl          WindowController
	notifMu             sync.Mutex
	notifier            NotificationService
	notifEnabled        atomic.Bool
	notifPreview        atomic.Bool
	notifSound          atomic.Bool
	notifBadge          atomic.Bool
	windowForeground    atomic.Bool
	lastNotifiedMsgID   map[notificationPeerKey]int64
	notifTargets        map[string]notificationTarget
	lastBadgeCount      int
	bitmaps             *storage.BitmapCache
	bitmapMu            sync.Mutex
	bitmapInFlight      map[string]bool
	bitmapSem           chan struct{}
	bitmapNotifyPending atomic.Bool
	avatarMu            sync.RWMutex
	avatarPaths         map[string]string
	avatarNotifyPending atomic.Bool
	avatarInFlight      map[string]bool
	mediaInFlight       map[string]bool
	mediaFailed         map[string]bool
	mediaRuntime        map[string]mediaRuntimeStatus
	mediaProgressLast   map[string]progressThrottleEntry
	mediaPrefetchSem    chan struct{}
	pendingTGLink       string
	nextLocalID         atomic.Int64
	scrollReqSeq        atomic.Uint64
	historyMu           sync.Mutex
	activePeer          domain.PeerKey
	hasNewer            bool
	loadingOlderPeer    domain.PeerKey
	loadingNewerPeer    domain.PeerKey
	unreadVisitPeer     domain.PeerKey
	unreadVisitAnchor   int64
	unreadVisitCount    int
	unreadPositioned    bool
	lastReadSentPeer    domain.PeerKey
	lastReadSentID      int64
	voiceMu             sync.Mutex
	voicePlay           *voicePlaybackSession
	voiceRec            *voiceRecordSession
	streamMu            sync.Mutex
	streamSrv           *videoStreamServer
	activeStreamToken   string
	refRefreshMu        sync.Mutex
	refRefreshInFlight  map[string]*fileRefRefreshCall
	clearingCache       atomic.Bool
	sidebarTab          domain.SidebarTab
	contactsLoaded      map[domain.AccountID]bool
	contactsLoading     map[domain.AccountID]bool
	profileSaving       atomic.Bool
	joiningPeer         atomic.Bool
	rootCtx             context.Context
	rootCancel          context.CancelFunc
	closed              bool
	wg                  sync.WaitGroup
}

type progressThrottleEntry struct {
	at       time.Time
	progress float64
}

type pendingAuthSession struct {
	accountID     domain.AccountID
	backend       backend.Backend
	cancel        context.CancelFunc
	qrCancel      context.CancelFunc
	connectedCh   chan struct{}
	connectDone   chan struct{}
	connectErr    error
	cfgSig        string
	phoneCodeHash string
	phone         string
}

// NewAccountManager builds the coordinator, hydrates persisted or seeded accounts,
// and prepares UI signals without starting network I/O until Start is called.
func NewAccountManager(opts ManagerOptions) (*AccountManager, error) {
	if opts.Registry == nil {
		return nil, fmt.Errorf("registry is required")
	}
	if opts.Factory == nil {
		return nil, fmt.Errorf("backend factory is required")
	}
	disp := opts.Dispatcher
	if disp == nil {
		disp = NewSerialDispatcher()
	}
	grace := opts.DisconnectGrace
	if grace == 0 && !opts.MockMode {
		grace = 3 * time.Second
	}
	reconnectDelay := opts.ReconnectDelay
	if reconnectDelay <= 0 {
		reconnectDelay = time.Second
	}
	botCallbackTimeout := opts.BotCallbackTimeout
	if botCallbackTimeout <= 0 {
		botCallbackTimeout = 30 * time.Second
	}

	ctx, cancel := context.WithCancel(context.Background())
	m := &AccountManager{
		registry:           opts.Registry,
		factory:            opts.Factory,
		dispatcher:         disp,
		disconnectGrace:    grace,
		reconnectDelay:     reconnectDelay,
		botCallbackTimeout: botCallbackTimeout,
		mockMode:           opts.MockMode,
		audioBackend:       opts.AudioBackend,
		downloadsDir:       strings.TrimSpace(opts.DownloadsDir),
		State:              NewRootState(),
		runtimes:           make(map[domain.AccountID]*AccountRuntime),
		lastNotifiedMsgID:  make(map[notificationPeerKey]int64),
		notifTargets:       make(map[string]notificationTarget),
		lastBadgeCount:     -1,
		bitmaps:            storage.NewBitmapCache(384),
		bitmapInFlight:     make(map[string]bool),
		bitmapSem:          make(chan struct{}, 4),
		avatarPaths:        make(map[string]string),
		avatarInFlight:     make(map[string]bool),
		mediaInFlight:      make(map[string]bool),
		mediaFailed:        make(map[string]bool),
		mediaRuntime:       make(map[string]mediaRuntimeStatus),
		mediaProgressLast:  make(map[string]progressThrottleEntry),
		mediaPrefetchSem:   make(chan struct{}, 4),
		refRefreshInFlight: make(map[string]*fileRefRefreshCall),
		sidebarTab:         domain.SidebarTabChats,
		contactsLoaded:     make(map[domain.AccountID]bool),
		contactsLoading:    make(map[domain.AccountID]bool),
		rootCtx:            ctx,
		rootCancel:         cancel,
	}

	cfg := m.registry.Snapshot()
	if len(cfg.Accounts) == 0 && len(opts.SeedAccounts) > 0 {
		_ = m.registry.Update(func(c *storage.GlobalConfig) {
			c.Accounts = append([]domain.AccountProfile(nil), opts.SeedAccounts...)
			c.ActiveAccountID = opts.SeedAccounts[0].ID
		})
		cfg = m.registry.Snapshot()
	}

	// Populate settings signals from persisted config.
	if cfg.Credentials.APIID > 0 {
		m.State.APIIDInput.Set(strconv.Itoa(cfg.Credentials.APIID))
	}
	m.State.APIHashInput.Set(cfg.Credentials.APIHash)
	if cfg.GlobalProxy.Type != "" {
		m.State.ProxyTypeInput.Set(string(cfg.GlobalProxy.Type))
	}
	m.State.ProxyHostInput.Set(cfg.GlobalProxy.Host)
	if cfg.GlobalProxy.Port > 0 {
		m.State.ProxyPortInput.Set(strconv.Itoa(cfg.GlobalProxy.Port))
	}
	m.State.ProxyUserInput.Set(cfg.GlobalProxy.Username)
	m.State.ProxyPassInput.Set(cfg.GlobalProxy.Password)
	m.State.ThemeMode.Set(domain.NormalizeThemeMode(cfg.ThemeMode, cfg.DarkMode))
	m.State.CloseToTray.Set(cfg.CloseToTray)
	m.notifEnabled.Store(cfg.NotificationsEnabled)
	m.notifPreview.Store(cfg.NotificationPreview)
	m.notifSound.Store(cfg.NotificationSound)
	m.notifBadge.Store(cfg.NotificationBadge)
	m.State.NotificationsEnabled.Set(cfg.NotificationsEnabled)
	m.State.NotificationPreview.Set(cfg.NotificationPreview)
	m.State.NotificationSound.Set(cfg.NotificationSound)
	m.State.NotificationBadge.Set(cfg.NotificationBadge)

	for i := range cfg.Accounts {
		cfg.Accounts[i].Connection = domain.ConnSleeping
		rt, err := m.ensureRuntimeLocked(cfg.Accounts[i])
		if err != nil {
			return nil, err
		}
		if rt.Cache != nil {
			if cfg.Accounts[i].AvatarLocalPath != "" {
				cfg.Accounts[i].AvatarLocalPath = rt.Cache.ResolveMediaPath(cfg.Accounts[i].AvatarLocalPath)
			}
			if cfg.Accounts[i].AvatarLocalPath == "" && cfg.Accounts[i].AvatarFileKey != "" {
				if cached, found := rt.Cache.LookupMedia(cfg.Accounts[i].AvatarFileKey); found {
					cfg.Accounts[i].AvatarLocalPath = cached
				}
			}
			rt.Profile.AvatarLocalPath = cfg.Accounts[i].AvatarLocalPath
		}
	}

	m.State.Accounts.Set(cfg.Accounts)
	if len(cfg.Accounts) > 0 {
		active := cfg.ActiveAccountID
		if active == "" || m.runtimes[active] == nil {
			active = cfg.Accounts[0].ID
		}
		m.activeID = active
		m.State.ActiveAccountID.Set(active)
	}

	return m, nil
}

// SetDispatcher installs the window's UI-thread dispatcher once the MyGo view mounts.
func (m *AccountManager) SetDispatcher(d Dispatcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d != nil {
		m.dispatcher = d
	}
}

// SetWindowController connects the native desktop window (or a test double) to custom chrome buttons.
func (m *AccountManager) SetWindowController(wc WindowController) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.windowCtrl = wc
}

// MinimizeWindow minimizes the host desktop window.
func (m *AccountManager) MinimizeWindow() {
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if wc != nil {
		wc.Minimize()
	}
}

// ToggleMaximizeWindow toggles between maximized and normal window bounds.
func (m *AccountManager) ToggleMaximizeWindow() {
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if wc != nil {
		wc.ToggleMaximize()
	}
}

// CloseWindow closes the host desktop window directly.
func (m *AccountManager) CloseWindow() {
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if wc != nil {
		wc.Close()
	}
}

// RequestCloseWindow handles clicking the top-right close button or pressing OS window close:
// when CloseToTray is enabled it hides directly to the system tray; otherwise it opens the
// confirmation dialog asking whether to quit or minimize to the tray.
func (m *AccountManager) RequestCloseWindow() {
	if m.State.CloseToTray.Peek() {
		m.MinimizeToTray()
		return
	}
	m.post(func() {
		m.State.ShowCloseConfirm.Set(true)
	})
}

// CancelCloseConfirm dismisses the close confirmation dialog without hiding or quitting.
func (m *AccountManager) CancelCloseConfirm() {
	m.post(func() {
		m.State.ShowCloseConfirm.Set(false)
	})
}

// MinimizeToTray hides the main window to the OS system tray while keeping the active account alive.
func (m *AccountManager) MinimizeToTray() {
	m.post(func() {
		m.State.ShowCloseConfirm.Set(false)
	})
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if twc, ok := wc.(TrayWindowController); ok {
		twc.HideToTray()
		return
	}
	if wc != nil {
		wc.Minimize()
	}
}

// ConfirmMinimizeToTray handles confirming "最小化到托盘" from the close confirmation dialog,
// optionally persisting "默认最小化到托盘" when remember is true.
func (m *AccountManager) ConfirmMinimizeToTray(remember bool) {
	if remember {
		m.SetCloseToTray(true)
	}
	m.MinimizeToTray()
}

// ConfirmQuitApp handles confirming full application exit from the close dialog or tray menu.
func (m *AccountManager) ConfirmQuitApp() {
	m.post(func() {
		m.State.ShowCloseConfirm.Set(false)
	})
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if twc, ok := wc.(TrayWindowController); ok {
		twc.QuitApp()
		return
	}
	if wc != nil {
		wc.Close()
	}
}

// RestoreFromTray shows and focuses the main window from the OS system tray.
func (m *AccountManager) RestoreFromTray() {
	m.mu.Lock()
	wc := m.windowCtrl
	m.mu.Unlock()
	if twc, ok := wc.(TrayWindowController); ok {
		twc.RestoreFromTray()
	}
}

// PersistCloseToTray writes the CloseToTray preference into accounts.json without mutating signals.
func (m *AccountManager) PersistCloseToTray(enabled bool) {
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.CloseToTray = enabled
	})
}

// SetCloseToTray updates the reactive CloseToTray preference and persists it to disk.
func (m *AccountManager) SetCloseToTray(enabled bool) {
	m.PersistCloseToTray(enabled)
	m.post(func() {
		m.State.CloseToTray.Set(enabled)
	})
}

// SetWindowMaximized updates the reactive maximized flag for the custom restore/maximize icon.
func (m *AccountManager) SetWindowMaximized(maximized bool) {
	m.post(func() {
		m.State.WindowMaximized.Set(maximized)
	})
}

// IsMockMode reports whether the client is running with the offline multi-account demo backend.
func (m *AccountManager) IsMockMode() bool {
	return m.mockMode
}

// Start activates the initial account (hydrating cache immediately, then dialing MTProto).
func (m *AccountManager) Start() {
	m.mu.Lock()
	active := m.activeID
	m.mu.Unlock()
	if active != "" {
		m.SwitchAccount(active)
	}
}

// Close disconnects all active connections and waits for background workers to exit cleanly.
func (m *AccountManager) Close() {
	m.rootCancel()
	m.mu.Lock()
	m.closed = true
	if m.pendingAuth != nil {
		if m.pendingAuth.qrCancel != nil {
			m.pendingAuth.qrCancel()
		}
		if m.pendingAuth.cancel != nil {
			m.pendingAuth.cancel()
		}
		if m.pendingAuth.backend != nil {
			_ = m.pendingAuth.backend.Disconnect()
		}
		m.pendingAuth = nil
	}
	for _, rt := range m.runtimes {
		if rt.DisconnectTimer != nil {
			rt.DisconnectTimer.Stop()
			rt.DisconnectTimer = nil
		}
		if rt.Cancel != nil {
			rt.Cancel()
			rt.Cancel = nil
		}
		if rt.Backend != nil {
			_ = rt.Backend.Disconnect()
		}
	}
	m.mu.Unlock()
	m.CancelVoiceRecording()
	m.StopVoicePlayback()
	m.closeVideoStreamServer()
	m.wg.Wait()

	m.mu.Lock()
	for _, rt := range m.runtimes {
		if rt.Cache != nil {
			_ = rt.Cache.Close()
		}
	}
	m.mu.Unlock()
	if m.bitmaps != nil {
		m.bitmaps.Clear()
	}
}

func (m *AccountManager) goRun(fn func()) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		fn()
	}()
}

// SwitchAccount implements instant zero-flicker switching + Active-Only Keep-Alive scheduling:
// 1. Hydrates the target account's local cache immediately onto the UI.
// 2. Schedules a debounced disconnect for the previously active account.
// 3. Connects the target account and performs incremental dialog/message sync.
func (m *AccountManager) SwitchAccount(targetID domain.AccountID) {
	m.CancelVoiceRecording()
	m.StopVoicePlayback()
	m.stopActiveVideoStream()
	m.mu.Lock()
	target, ok := m.runtimes[targetID]
	if !ok {
		m.mu.Unlock()
		return
	}

	prevID := m.activeID
	var prev *AccountRuntime
	if prevID != "" && prevID != targetID {
		prev = m.runtimes[prevID]
	}

	// Cancel any pending disconnect if user switched back within the grace window.
	if target.DisconnectTimer != nil {
		target.DisconnectTimer.Stop()
		target.DisconnectTimer = nil
	}

	m.activeID = targetID
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.ActiveAccountID = targetID
	})

	// Schedule graceful disconnect for the previous account (Active-Only Keep-Alive).
	disconnectedPrevNow := false
	if prev != nil {
		disconnectedPrevNow = m.scheduleDisconnectLocked(prev)
	}

	cachedDialogs := target.Cache.Dialogs()
	cachedFilters := target.Cache.DialogFilters()
	if len(cachedFilters) == 0 {
		cachedFilters = domain.DefaultDialogFilters()
	}
	lastPeer := target.Cache.LastPeer()
	if lastPeer.IsZero() && len(cachedDialogs) > 0 {
		lastPeer = firstPreferredPeer(cachedDialogs)
	}
	cachedMsgs := target.Cache.Messages(lastPeer)
	savedDraft := target.Cache.Draft(lastPeer)
	alreadyConnected := target.Connected
	connState := target.Profile.Connection
	if !alreadyConnected {
		connState = domain.ConnConnecting
	}
	m.mu.Unlock()

	if disconnectedPrevNow {
		m.refreshAccountListAsync()
	}

	if prev != nil {
		if m.bitmaps != nil {
			m.bitmaps.Clear()
		}
		m.clearAvatarCache()
	}

	var lastDlg domain.Dialog
	for _, d := range cachedDialogs {
		if d.Peer == lastPeer {
			lastDlg = d
			break
		}
	}
	firstUnread := findFirstUnreadMessageID(cachedMsgs, lastDlg.ReadInboxMaxID, lastDlg.UnreadCount)
	hasNewer := lastDlg.LastMessageID > 0 && len(cachedMsgs) > 0 && maxServerMessageID(cachedMsgs) < lastDlg.LastMessageID
	hasOlder := len(cachedMsgs) == 0 || oldestServerMessageID(cachedMsgs) > 1
	m.resetHistoryVisit(lastPeer, lastDlg.ReadInboxMaxID, lastDlg.UnreadCount, firstUnread > 0 || lastDlg.UnreadCount == 0, hasNewer)
	var initScrollReq ChatScrollRequest
	if !lastPeer.IsZero() && (firstUnread > 0 || lastDlg.UnreadCount == 0) {
		initScrollReq = m.nextScrollReq(lastPeer, firstUnread, false)
	}

	// Step 1: Hydrate target account immediately on the UI thread (zero blank screen).
	m.post(func() {
		m.State.ActiveAccountID.Set(targetID)
		m.State.Connection.Set(connState)
		if !alreadyConnected {
			m.State.StatusBanner.Set("正在连接并同步增量消息…")
		} else {
			m.State.StatusBanner.Set("")
		}
		m.State.Dialogs.Set(cachedDialogs)
		m.State.DialogFilters.Set(cachedFilters)
		m.State.ViewingArchive.Set(false)
		m.State.ActivePeer.Set(lastPeer)
		m.State.Messages.Set(cachedMsgs)
		m.State.UnreadFirstMsgID.Set(firstUnread)
		m.State.LoadingOlderHistory.Set(false)
		m.State.HasMoreHistory.Set(hasOlder)
		m.State.LoadingNewerHistory.Set(false)
		m.State.HasNewerHistory.Set(hasNewer)
		if initScrollReq.Seq > 0 {
			m.State.ChatScrollReq.Set(initScrollReq)
		}
		m.State.Draft.Set(savedDraft)
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		m.State.EditingMsgID.Set(0)
		m.State.EditingPreview.Set("")
		m.State.PendingFilePath.Set("")
		m.State.PendingFileName.Set("")
		m.State.PendingFileIsImg.Set(false)
		m.State.PendingFileIsVideo.Set(false)
		m.State.PendingFileThumb.Set("")
		m.State.LightboxOpen.Set(false)
		m.State.LightboxMsgKey.Set(0)
		m.State.LightboxPath.Set("")
		m.State.LightboxStreamURL.Set("")
		m.State.LightboxDownloading.Set(false)
		m.State.LightboxError.Set("")
		m.State.HighlightedMsgID.Set(0)
		m.State.ActiveBotInfo.Set(nil)
		m.State.ReplyKeyboard.Set(nil)
		m.State.ShowReplyKeyboard.Set(false)
		m.State.InviteModalOpen.Set(false)
		m.State.BotAlertOpen.Set(false)
		m.State.SearchQuery.Set("")
		m.State.ShowChatSearch.Set(false)
		m.State.ChatSearchQuery.Set("")
		m.State.FolderIndex.Set(0)
		m.State.Contacts.Set(nil)
		m.State.ContactsLoading.Set(false)
		m.State.ContactsError.Set("")
		m.State.ContactSearchQuery.Set("")
		m.State.ProfileLoading.Set(false)
		m.State.ProfileSaving.Set(false)
		m.State.ProfileFirstName.Set(target.Profile.FirstName)
		m.State.ProfileLastName.Set(target.Profile.LastName)
		m.State.ProfileUsername.Set(target.Profile.Username)
		m.State.ProfileBio.Set(target.Profile.Bio)
		m.State.ProfileNotice.Set("")
		m.State.ProfileError.Set("")
	})

	// Step 2: Connect target account if sleeping/disconnected, otherwise refresh history.
	m.mu.Lock()
	delete(m.contactsLoaded, targetID)
	delete(m.contactsLoading, targetID)
	tab := m.sidebarTab
	m.mu.Unlock()
	if !alreadyConnected {
		m.connectRuntime(targetID)
	} else {
		if !lastPeer.IsZero() {
			m.loadHistoryAsync(targetID, lastPeer)
			m.loadBotInfoAsync(targetID, lastPeer)
		}
		switch tab {
		case domain.SidebarTabContacts:
			m.LoadContacts(true)
		case domain.SidebarTabProfile:
			m.LoadSelfFullProfile()
		}
	}
}

// SwitchAccountByIndex supports Cmd/Ctrl+1..9 account rail shortcuts (1-based index).
func (m *AccountManager) SwitchAccountByIndex(index int) {
	accounts := m.State.Accounts.Peek()
	if index < 1 || index > len(accounts) {
		return
	}
	m.SwitchAccount(accounts[index-1].ID)
}

func (m *AccountManager) scheduleDisconnectLocked(rt *AccountRuntime) bool {
	if rt.DisconnectTimer != nil {
		rt.DisconnectTimer.Stop()
	}
	grace := m.disconnectGrace
	if grace <= 0 {
		m.disconnectRuntimeLocked(rt)
		return true
	}
	rt.DisconnectTimer = time.AfterFunc(grace, func() {
		m.mu.Lock()
		if m.activeID == rt.Profile.ID {
			m.mu.Unlock()
			return
		}
		m.disconnectRuntimeLocked(rt)
		m.mu.Unlock()
		m.refreshAccountListAsync()
	})
	return false
}

func (m *AccountManager) disconnectRuntimeLocked(rt *AccountRuntime) {
	if rt.DisconnectTimer != nil {
		rt.DisconnectTimer.Stop()
		rt.DisconnectTimer = nil
	}
	rt.connGen++
	if rt.Cancel != nil {
		rt.Cancel()
		rt.Cancel = nil
	}
	if rt.Backend != nil {
		_ = rt.Backend.Disconnect()
	}
	rt.Connected = false
	rt.everConnected = false
	rt.Profile.Connection = domain.ConnSleeping
}

// ReconnectActiveAccount cancels any stalled connection or backoff sleep for the active account,
// rebuilds its backend with the latest proxy/API settings, and immediately reconnects.
func (m *AccountManager) ReconnectActiveAccount() {
	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || m.closed {
		m.mu.Unlock()
		return
	}
	if rt.DisconnectTimer != nil {
		rt.DisconnectTimer.Stop()
		rt.DisconnectTimer = nil
	}
	rt.connGen++
	if rt.Cancel != nil {
		rt.Cancel()
		rt.Cancel = nil
	}
	if rt.Backend != nil {
		_ = rt.Backend.Disconnect()
		// Clear backend so updated proxy or credential settings take effect cleanly.
		rt.Backend = nil
	}
	rt.Connected = false
	rt.everConnected = false
	rt.Profile.Connection = domain.ConnConnecting
	m.clearMediaFailedLocked(id)
	m.mu.Unlock()

	m.refreshAccountListAsync()
	m.post(func() {
		if m.State.ActiveAccountID.Peek() == id {
			m.State.Connection.Set(domain.ConnConnecting)
			m.State.StatusBanner.Set("正在重新建立 MTProto 连接…")
		}
	})
	m.connectRuntime(id)
}

func (m *AccountManager) clearMediaFailedLocked(id domain.AccountID) {
	prefix := string(id) + ":"
	for k := range m.mediaFailed {
		if strings.HasPrefix(k, prefix) {
			delete(m.mediaFailed, k)
		}
	}
}

func isPermanentAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	upper := strings.ToUpper(msg)
	for _, token := range []string{
		"AUTH_KEY_UNREGISTERED",
		"AUTH_KEY_DUPLICATED",
		"SESSION_REVOKED",
		"SESSION_EXPIRED",
		"USER_DEACTIVATED",
		"USER_DEACTIVATED_BAN",
		"缺少 TELEGRAM API ID",
	} {
		if strings.Contains(upper, token) {
			return true
		}
	}
	return false
}

func formatReconnectDelay(d time.Duration) string {
	if d < time.Second {
		return "1 秒"
	}
	return fmt.Sprintf("%d 秒", int(d.Round(time.Second)/time.Second))
}

func (m *AccountManager) connectRuntime(id domain.AccountID) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok || m.closed {
		m.mu.Unlock()
		return
	}
	if rt.Cancel != nil {
		rt.Cancel()
		rt.Cancel = nil
	}
	rt.connGen++
	gen := rt.connGen
	runCtx, cancel := context.WithCancel(m.rootCtx)
	rt.Cancel = cancel
	initialDelay := m.reconnectDelay
	if initialDelay <= 0 {
		initialDelay = time.Second
	}
	maxDelay := 30 * time.Second
	if initialDelay < 200*time.Millisecond {
		maxDelay = max(initialDelay*8, 100*time.Millisecond)
	}
	m.mu.Unlock()

	m.goRun(func() {
		delay := initialDelay
		for {
			m.mu.Lock()
			rt, ok := m.runtimes[id]
			if !ok || m.closed || m.activeID != id || rt.connGen != gen || runCtx.Err() != nil {
				m.mu.Unlock()
				return
			}
			if rt.Backend == nil {
				cfg := m.registry.Snapshot()
				b, err := m.factory(backend.Config{
					Account:      rt.Profile,
					GlobalProxy:  cfg.GlobalProxy,
					Credentials:  cfg.Credentials,
					SessionStore: rt.Session,
					Cache:        rt.Cache,
				})
				if err != nil {
					rt.Connected = false
					rt.Profile.Connection = domain.ConnError
					m.mu.Unlock()
					m.refreshAccountListAsync()
					m.post(func() {
						if m.State.ActiveAccountID.Peek() == id && m.isCurrentGen(id, gen) {
							m.State.Connection.Set(domain.ConnError)
							m.State.StatusBanner.Set(err.Error())
						}
					})
					if isPermanentAuthError(err) {
						return
					}
					timer := time.NewTimer(delay)
					select {
					case <-timer.C:
					case <-runCtx.Done():
						timer.Stop()
						return
					}
					delay = min(delay*2, maxDelay)
					continue
				}
				rt.Backend = b
			}
			rt.everConnected = false
			b := rt.Backend
			m.mu.Unlock()

			err := b.Connect(runCtx, func(ev domain.Event) {
				m.handleBackendEventForGen(gen, ev)
			})

			if runCtx.Err() != nil {
				return
			}

			m.mu.Lock()
			rt, ok = m.runtimes[id]
			if !ok || m.closed || m.activeID != id || rt.connGen != gen {
				m.mu.Unlock()
				return
			}
			wasHealthy := rt.everConnected
			rt.Connected = false
			rt.everConnected = false
			if isPermanentAuthError(err) {
				rt.Profile.Connection = domain.ConnError
				m.mu.Unlock()
				m.refreshAccountListAsync()
				m.post(func() {
					if m.State.ActiveAccountID.Peek() == id && m.isCurrentGen(id, gen) {
						m.State.Connection.Set(domain.ConnError)
						m.State.StatusBanner.Set("登录会话已失效，请重新登录：" + err.Error())
					}
				})
				return
			}
			if wasHealthy {
				delay = initialDelay
			}
			rt.Profile.Connection = domain.ConnConnecting
			m.mu.Unlock()

			m.refreshAccountListAsync()
			bannerText := fmt.Sprintf("MTProto 连接已断开，将在 %s后自动重连…", formatReconnectDelay(delay))
			if err != nil && strings.TrimSpace(err.Error()) != "" {
				bannerText = fmt.Sprintf("MTProto 连接断开（%s），将在 %s后自动重连…", err.Error(), formatReconnectDelay(delay))
			}
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == id && m.isCurrentGen(id, gen) {
					m.State.Connection.Set(domain.ConnConnecting)
					m.State.StatusBanner.Set(bannerText)
				}
			})

			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-runCtx.Done():
				timer.Stop()
				return
			}
			delay = min(delay*2, maxDelay)
		}
	})
}

func (m *AccountManager) isCurrentGen(id domain.AccountID, gen uint64) bool {
	if gen == 0 {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rt, ok := m.runtimes[id]
	return ok && !m.closed && m.activeID == id && rt.connGen == gen
}

func (m *AccountManager) handleBackendEvent(ev domain.Event) {
	m.handleBackendEventForGen(0, ev)
}

func (m *AccountManager) handleBackendEventForGen(gen uint64, ev domain.Event) {
	m.mu.Lock()
	rt, ok := m.runtimes[ev.AccountID]
	if !ok {
		m.mu.Unlock()
		return
	}
	if gen != 0 && rt.connGen != gen {
		m.mu.Unlock()
		return
	}
	isActive := m.activeID == ev.AccountID

	switch ev.Kind {
	case domain.EventConnectionChanged:
		rt.Profile.Connection = ev.Connection
		rt.Connected = ev.Connection == domain.ConnConnected
		if ev.Connection == domain.ConnConnected {
			rt.everConnected = true
			m.clearMediaFailedLocked(ev.AccountID)
		}
		m.mu.Unlock()
		m.refreshAccountListAsync()
		if isActive {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() != ev.AccountID || !m.isCurrentGen(ev.AccountID, gen) {
					return
				}
				m.State.Connection.Set(ev.Connection)
				switch ev.Connection {
				case domain.ConnConnecting:
					if strings.TrimSpace(ev.ErrorText) != "" {
						m.State.StatusBanner.Set(ev.ErrorText)
					} else {
						m.State.StatusBanner.Set("正在建立 MTProto 连接…")
					}
				case domain.ConnSyncing:
					m.State.StatusBanner.Set("正在补齐离线消息差量…")
				case domain.ConnConnected:
					m.State.StatusBanner.Set("")
				case domain.ConnError:
					m.State.StatusBanner.Set("连接异常：" + ev.ErrorText)
				}
			})
			if ev.Connection == domain.ConnConnected {
				m.prefetchAccountAvatar(ev.AccountID)
				switch m.currentSidebarTab() {
				case domain.SidebarTabContacts:
					m.LoadContacts(true)
				case domain.SidebarTabProfile:
					m.LoadSelfFullProfile()
				}
			}
		}

	case domain.EventDialogsSynced:
		dialogs := append([]domain.Dialog(nil), ev.Dialogs...)
		m.historyMu.Lock()
		curActivePeer := m.activePeer
		m.historyMu.Unlock()
		if isActive && !curActivePeer.IsZero() && findDialogIndex(dialogs, curActivePeer) < 0 {
			if prevDlg, ok := m.findDialogSnapshotLocked(rt, curActivePeer); ok && prevDlg.NotJoined {
				dialogs = append(dialogs, prevDlg)
			}
		}
		for i := range dialogs {
			if dialogs[i].AvatarLocalPath == "" && dialogs[i].AvatarFileKey != "" {
				if cachedAvatar, found := rt.Cache.LookupMedia(dialogs[i].AvatarFileKey); found {
					dialogs[i].AvatarLocalPath = cachedAvatar
				}
			}
		}
		sortDialogs(dialogs)
		_ = rt.Cache.SaveDialogs(dialogs)
		totalUnread := sumUnread(dialogs)
		rt.Profile.LastUnread = totalUnread
		_ = m.registry.Update(func(c *storage.GlobalConfig) {
			for i := range c.Accounts {
				if c.Accounts[i].ID == ev.AccountID {
					c.Accounts[i].LastUnread = totalUnread
					break
				}
			}
		})
		selectedPeer := rt.Cache.LastPeer()
		if isActive && !curActivePeer.IsZero() {
			selectedPeer = curActivePeer
		}
		if selectedPeer.IsZero() && len(dialogs) > 0 {
			selectedPeer = firstPreferredPeer(dialogs)
			_ = rt.Cache.SaveLastPeer(selectedPeer)
		}
		var selectedDlg domain.Dialog
		for _, d := range dialogs {
			if d.Peer == selectedPeer {
				selectedDlg = d
				break
			}
		}
		pendingLink := ""
		if isActive && m.pendingTGLink != "" {
			pendingLink = m.pendingTGLink
			m.pendingTGLink = ""
		}
		m.mu.Unlock()

		m.refreshAccountListAsync()
		if isActive {
			if !selectedPeer.IsZero() {
				m.historyMu.Lock()
				if m.unreadVisitPeer != selectedPeer {
					m.activePeer = selectedPeer
					m.hasNewer = false
					m.unreadVisitPeer = selectedPeer
					m.unreadVisitAnchor = selectedDlg.ReadInboxMaxID
					m.unreadVisitCount = selectedDlg.UnreadCount
					m.unreadPositioned = false
				}
				m.historyMu.Unlock()
			}
			m.post(func() {
				m.State.Dialogs.Set(dialogs)
				if m.State.ActivePeer.Peek().IsZero() && !selectedPeer.IsZero() {
					m.State.ActivePeer.Set(selectedPeer)
				}
			})
			m.autoPrefetchDialogAvatars(ev.AccountID, dialogs)
			if pendingLink != "" {
				m.OpenTGLink(pendingLink)
			} else if !selectedPeer.IsZero() {
				m.loadHistoryAsync(ev.AccountID, selectedPeer)
				m.loadBotInfoAsync(ev.AccountID, selectedPeer)
				m.refreshPeerDialogInfoAsync(ev.AccountID, selectedPeer)
			}
		}

	case domain.EventDialogFiltersSynced:
		filters := append([]domain.DialogFilter(nil), ev.DialogFilters...)
		if len(filters) == 0 {
			filters = domain.DefaultDialogFilters()
		}
		_ = rt.Cache.SaveDialogFilters(filters)
		m.mu.Unlock()
		if isActive {
			m.post(func() {
				m.State.DialogFilters.Set(filters)
				if idx := m.State.FolderIndex.Peek(); idx < 0 || idx >= len(filters) {
					m.State.FolderIndex.Set(0)
				}
			})
		}

	case domain.EventNewMessage:
		if ev.Message == nil {
			m.mu.Unlock()
			return
		}
		msg := *ev.Message
		viewingOlderWindow := isActive && m.peerHasNewer(msg.Peer)
		var msgs []domain.Message
		if !viewingOlderWindow {
			msgs = rt.Cache.Messages(msg.Peer)
			msgs = appendUniqueMessage(msgs, msg)
			_ = rt.Cache.SaveMessages(msg.Peer, msgs)
		}

		dialogs := rt.Cache.Dialogs()
		updated := false
		var matchedDlg domain.Dialog
		hasMatchedDlg := false
		for i := range dialogs {
			if dialogs[i].Peer == msg.Peer {
				dialogs[i].LastMessageID = msg.ID
				dialogs[i].LastMessageSender = msg.SenderName
				if msg.Text != "" {
					dialogs[i].LastMessageText = msg.Text
				} else if msg.Media != nil {
					dialogs[i].LastMessageText = mediaSummaryLabel(*msg.Media)
				}
				dialogs[i].LastMessageAt = msg.Date
				if !msg.Outgoing && (!isActive || rt.Cache.LastPeer() != msg.Peer || viewingOlderWindow) {
					dialogs[i].UnreadCount++
				}
				matchedDlg = dialogs[i]
				hasMatchedDlg = true
				updated = true
				break
			}
		}
		if updated {
			sortDialogs(dialogs)
			_ = rt.Cache.SaveDialogs(dialogs)
			rt.Profile.LastUnread = sumUnread(dialogs)
		}
		accountName := rt.Profile.DisplayName()
		multiAccount := len(m.runtimes) > 1
		notifAvatarPath := m.resolveNotificationAvatarPathLocked(rt, matchedDlg, hasMatchedDlg, msg)
		m.mu.Unlock()

		m.refreshAccountListAsync()
		if isActive {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() != ev.AccountID {
					return
				}
				if updated {
					m.State.Dialogs.Set(dialogs)
				}
				if !viewingOlderWindow && m.State.ActivePeer.Peek() == msg.Peer {
					m.State.Messages.Set(m.latestCachedMessagesForActivePeer(ev.AccountID, msg.Peer, msgs))
				}
			})
			if !viewingOlderWindow {
				if msg.ReplyMarkup != nil {
					m.syncReplyKeyboard(msg.Peer, msgs)
				}
				if msg.Media != nil {
					m.autoPrefetchMedia(ev.AccountID, msg.Peer, []domain.Message{msg})
				}
			}
		}
		m.maybeNotifyIncomingMessage(ev.AccountID, isActive, viewingOlderWindow, msg, matchedDlg, hasMatchedDlg, accountName, multiAccount, notifAvatarPath)

	case domain.EventMessageEdited:
		if ev.Message == nil {
			m.mu.Unlock()
			return
		}
		edited := *ev.Message
		msgs := rt.Cache.Messages(edited.Peer)
		found := false
		for i := range msgs {
			if msgs[i].ID == edited.ID {
				updated := preserveCachedMedia(msgs[i], edited)
				msgs[i].Text = updated.Text
				msgs[i].Entities = updated.Entities
				msgs[i].EditDate = updated.EditDate
				msgs[i].ReplyMarkup = updated.ReplyMarkup
				msgs[i].Media = updated.Media
				found = true
				break
			}
		}
		if found {
			_ = rt.Cache.SaveMessages(edited.Peer, msgs)
		}
		dialogs := m.syncDialogTopLocked(rt, edited.Peer, msgs)
		m.mu.Unlock()

		if isActive {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() != ev.AccountID {
					return
				}
				if dialogs != nil {
					m.State.Dialogs.Set(dialogs)
				}
				if found && m.State.ActivePeer.Peek() == edited.Peer {
					m.State.Messages.Set(m.latestCachedMessagesForActivePeer(ev.AccountID, edited.Peer, msgs))
				}
			})
			if found {
				m.syncReplyKeyboard(edited.Peer, msgs)
				if edited.Media != nil {
					m.autoPrefetchMedia(ev.AccountID, edited.Peer, []domain.Message{edited})
				}
			}
		}

	case domain.EventMessagesDeleted:
		targetPeer := ev.Peer
		if targetPeer.IsZero() {
			targetPeer = rt.Cache.LastPeer()
		}
		if targetPeer.IsZero() || len(ev.MessageIDs) == 0 {
			m.mu.Unlock()
			return
		}
		delSet := make(map[int64]bool, len(ev.MessageIDs))
		for _, mid := range ev.MessageIDs {
			delSet[mid] = true
		}
		msgs := rt.Cache.Messages(targetPeer)
		kept := make([]domain.Message, 0, len(msgs))
		for _, item := range msgs {
			if !delSet[item.ID] {
				kept = append(kept, item)
			}
		}
		_ = rt.Cache.SaveMessages(targetPeer, kept)
		dialogs := m.syncDialogTopLocked(rt, targetPeer, kept)
		m.mu.Unlock()

		if isActive {
			m.post(func() {
				if dialogs != nil {
					m.State.Dialogs.Set(dialogs)
				}
				if m.State.ActivePeer.Peek() == targetPeer {
					m.State.Messages.Set(kept)
				}
			})
		}

	case domain.EventOutboxRead:
		if ev.Peer.IsZero() || ev.MaxReadID <= 0 {
			m.mu.Unlock()
			return
		}
		msgs := rt.Cache.Messages(ev.Peer)
		changed := false
		for i := range msgs {
			if msgs[i].Outgoing && msgs[i].ID > 0 && msgs[i].ID <= ev.MaxReadID && msgs[i].Status != domain.StatusRead {
				msgs[i].Status = domain.StatusRead
				changed = true
			}
		}
		if changed {
			_ = rt.Cache.SaveMessages(ev.Peer, msgs)
		}
		m.mu.Unlock()

		if changed && isActive {
			m.post(func() {
				if m.State.ActivePeer.Peek() == ev.Peer {
					m.State.Messages.Set(msgs)
				}
			})
		}

	case domain.EventProfileUpdated:
		if ev.Profile != nil {
			prevFileKey := rt.Profile.AvatarFileKey
			rt.Profile.FirstName = ev.Profile.FirstName
			rt.Profile.LastName = ev.Profile.LastName
			rt.Profile.Username = ev.Profile.Username
			if ev.Profile.Bio != "" {
				rt.Profile.Bio = ev.Profile.Bio
			}
			if strings.TrimSpace(ev.Profile.Phone) != "" {
				rt.Profile.Phone = ev.Profile.Phone
			}
			rt.Profile.UserID = ev.Profile.UserID
			rt.Profile.AvatarPhotoID = ev.Profile.AvatarPhotoID
			rt.Profile.AvatarDCID = ev.Profile.AvatarDCID
			rt.Profile.AvatarFileKey = ev.Profile.AvatarFileKey
			switch {
			case ev.Profile.AvatarPhotoID == 0:
				rt.Profile.AvatarLocalPath = ""
			case ev.Profile.AvatarLocalPath != "":
				rt.Profile.AvatarLocalPath = ev.Profile.AvatarLocalPath
			case ev.Profile.AvatarFileKey != prevFileKey:
				rt.Profile.AvatarLocalPath = ""
			}
			if rt.Profile.AvatarLocalPath == "" && rt.Profile.AvatarFileKey != "" && rt.Cache != nil {
				if cached, found := rt.Cache.LookupMedia(rt.Profile.AvatarFileKey); found {
					rt.Profile.AvatarLocalPath = cached
				}
			}
			avatarLocal := rt.Profile.AvatarLocalPath
			bioVal := rt.Profile.Bio
			_ = m.registry.Update(func(c *storage.GlobalConfig) {
				for i := range c.Accounts {
					if c.Accounts[i].ID == ev.AccountID {
						c.Accounts[i].FirstName = ev.Profile.FirstName
						c.Accounts[i].LastName = ev.Profile.LastName
						c.Accounts[i].Username = ev.Profile.Username
						c.Accounts[i].Bio = bioVal
						if strings.TrimSpace(ev.Profile.Phone) != "" {
							c.Accounts[i].Phone = ev.Profile.Phone
						}
						c.Accounts[i].UserID = ev.Profile.UserID
						c.Accounts[i].AvatarPhotoID = ev.Profile.AvatarPhotoID
						c.Accounts[i].AvatarDCID = ev.Profile.AvatarDCID
						c.Accounts[i].AvatarFileKey = ev.Profile.AvatarFileKey
						c.Accounts[i].AvatarLocalPath = avatarLocal
						break
					}
				}
			})
		}
		m.mu.Unlock()
		m.refreshAccountListAsync()
		if isActive {
			m.prefetchAccountAvatar(ev.AccountID)
		}

	default:
		m.mu.Unlock()
	}
}

// SelectPeer switches the active conversation, hydrates cached messages, positions at the first
// unread message (or newest message when all caught up), and fetches fresh/centered history.
func (m *AccountManager) SelectPeer(peer domain.PeerKey) {
	if peer.IsZero() {
		return
	}
	m.historyMu.Lock()
	curActivePeer := m.activePeer
	m.historyMu.Unlock()
	prevPeer := m.State.ActivePeer.Peek()
	if curActivePeer == peer && prevPeer == peer && len(m.State.Messages.Peek()) > 0 {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}

	// Persist current draft before leaving previous peer (in-memory no-op when unchanged).
	if !prevPeer.IsZero() && prevPeer != peer {
		_ = rt.Cache.SaveDraft(prevPeer, m.State.Draft.Peek())
	}

	_ = rt.Cache.SaveLastPeer(peer)
	cachedMsgs := rt.Cache.Messages(peer)
	m.applyMediaRuntimeLocked(id, peer, cachedMsgs)
	draft := rt.Cache.Draft(peer)
	dlg, _ := m.findDialogSnapshotLocked(rt, peer)
	m.mu.Unlock()

	firstUnread := findFirstUnreadMessageID(cachedMsgs, dlg.ReadInboxMaxID, dlg.UnreadCount)
	positioned := firstUnread > 0 || dlg.UnreadCount == 0
	hasNewer := dlg.LastMessageID > 0 && len(cachedMsgs) > 0 && maxServerMessageID(cachedMsgs) < dlg.LastMessageID
	hasOlder := len(cachedMsgs) == 0 || oldestServerMessageID(cachedMsgs) > 1
	m.resetHistoryVisit(peer, dlg.ReadInboxMaxID, dlg.UnreadCount, positioned, hasNewer)
	m.clearPeerNotification(id, peer)

	var scrollReq ChatScrollRequest
	if positioned {
		scrollReq = m.nextScrollReq(peer, firstUnread, false)
	}

	kb := latestReplyKeyboard(cachedMsgs)
	m.post(func() {
		if m.State.ActiveAccountID.Peek() != id {
			return
		}
		m.historyMu.Lock()
		stillTarget := m.activePeer == peer
		m.historyMu.Unlock()
		if !stillTarget {
			return
		}
		m.State.ActivePeer.Set(peer)
		m.State.Messages.Set(cachedMsgs)
		m.State.UnreadFirstMsgID.Set(firstUnread)
		m.State.LoadingOlderHistory.Set(false)
		m.State.HasMoreHistory.Set(hasOlder)
		m.State.LoadingNewerHistory.Set(false)
		m.State.HasNewerHistory.Set(hasNewer)
		if scrollReq.Seq > 0 {
			m.State.ChatScrollReq.Set(scrollReq)
		}
		m.State.Draft.Set(draft)
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		m.State.HighlightedMsgID.Set(0)
		m.State.ActiveBotInfo.Set(nil)
		m.State.ReplyKeyboard.Set(kb)
		m.State.ShowReplyKeyboard.Set(kb != nil)
		m.State.ShowChatSearch.Set(false)
		m.State.ChatSearchQuery.Set("")
		m.State.JoiningPeer.Set(false)
	})
	if len(cachedMsgs) > 0 {
		m.goRun(func() {
			m.prewarmMessageBitmaps(cachedMsgs)
			m.autoPrefetchSenderAvatars(id, peer, cachedMsgs)
			m.autoPrefetchMedia(id, peer, cachedMsgs)
		})
	}
	m.loadHistoryAsync(id, peer)
	m.loadBotInfoAsync(id, peer)
	m.refreshPeerDialogInfoAsync(id, peer)
}

// SendDraft commits a pending edit, uploads a staged attachment, or sends an optimistic text message.
func (m *AccountManager) SendDraft() {
	text := strings.TrimSpace(m.State.Draft.Peek())
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}

	if editID := m.State.EditingMsgID.Peek(); editID > 0 {
		if text == "" {
			return
		}
		m.commitEdit(peer, editID, text)
		return
	}

	replyTo := m.State.ReplyToID.Peek()
	replyPreview := m.State.ReplyPreview.Peek()
	if pendingFile := m.State.PendingFilePath.Peek(); pendingFile != "" {
		m.sendPendingFile(peer, pendingFile, text, replyTo, replyPreview)
		return
	}

	if text == "" {
		return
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
		Text:         text,
		Status:       domain.StatusSending,
		RandomID:     randomID,
	}

	msgs := append(rt.Cache.Messages(peer), optimistic)
	_ = rt.Cache.SaveMessages(peer, msgs)
	_ = rt.Cache.SaveDraft(peer, "")

	dialogs := rt.Cache.Dialogs()
	for i := range dialogs {
		if dialogs[i].Peer == peer {
			dialogs[i].LastMessageSender = rt.Profile.DisplayName()
			dialogs[i].LastMessageText = text
			dialogs[i].LastMessageAt = optimistic.Date
			dialogs[i].Draft = ""
			break
		}
	}
	sortDialogs(dialogs)
	_ = rt.Cache.SaveDialogs(dialogs)
	b := rt.Backend
	m.mu.Unlock()

	m.post(func() {
		m.State.Draft.Set("")
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
		m.State.Messages.Set(msgs)
		m.State.Dialogs.Set(dialogs)
	})

	if b == nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		sent, err := b.SendMessage(ctx, peer, text, replyTo, randomID)

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		cur := rt.Cache.Messages(peer)
		for i := range cur {
			if cur[i].LocalID == localID {
				if err != nil {
					cur[i].Status = domain.StatusFailed
				} else if sent != nil {
					cur[i].ID = sent.ID
					cur[i].Status = domain.StatusSent
					cur[i].Date = sent.Date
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
			if err != nil {
				m.handleSendNotMemberError(id, peer, err)
			}
		}
	}()
}

// SetReply targets a specific message for replying in the composer.
func (m *AccountManager) SetReply(msg domain.Message) {
	m.post(func() {
		m.State.ReplyToID.Set(msg.ID)
		preview := msg.Text
		if len([]rune(preview)) > 60 {
			preview = string([]rune(preview)[:60]) + "…"
		}
		m.State.ReplyPreview.Set(msg.SenderName + ": " + preview)
	})
}

// ClearReply removes the active reply quote bar.
func (m *AccountManager) ClearReply() {
	m.post(func() {
		m.State.ReplyToID.Set(0)
		m.State.ReplyPreview.Set("")
	})
}

// PersistThemeMode writes the appearance mode preference into accounts.json without mutating signals.
func (m *AccountManager) PersistThemeMode(mode domain.ThemeMode) {
	mode = domain.NormalizeThemeMode(mode, false)
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.ThemeMode = mode
		c.DarkMode = mode == domain.ThemeDark
	})
}

// SetThemeMode updates the reactive appearance preference (auto / light / dark) and persists it to disk.
func (m *AccountManager) SetThemeMode(mode domain.ThemeMode) {
	mode = domain.NormalizeThemeMode(mode, false)
	m.PersistThemeMode(mode)
	m.post(func() {
		m.State.ThemeMode.Set(mode)
	})
}

// OpenAddAccountModal starts an isolated login flow without disrupting the current active account.
func (m *AccountManager) OpenAddAccountModal() {
	m.CancelPendingAuth()
	m.post(func() {
		m.State.AuthStep.Set(domain.AuthStepPhone)
		m.State.AuthPhone.Set("")
		m.State.AuthCode.Set("")
		m.State.AuthCodeLength.Set(6)
		m.State.AuthCodeHint.Set("")
		m.State.AuthPassword.Set("")
		m.State.AuthPasswordHint.Set("")
		m.State.AuthQRURL.Set("")
		m.State.AuthLoading.Set(false)
		m.State.AuthError.Set("")
		m.State.ShowAddAccount.Set(true)
	})
}

// CancelPendingAuth aborts any in-progress login modal and keeps the current active account untouched.
func (m *AccountManager) CancelPendingAuth() {
	m.mu.Lock()
	pa := m.pendingAuth
	m.pendingAuth = nil
	m.mu.Unlock()

	m.cleanupPendingAuth(pa)
	m.post(func() {
		m.State.ShowAddAccount.Set(false)
		m.State.AuthLoading.Set(false)
		m.State.AuthError.Set("")
		m.State.AuthQRURL.Set("")
	})
}

// SwitchAuthToPhone cancels any in-flight QR login loop and switches the login card back to phone entry.
func (m *AccountManager) SwitchAuthToPhone() {
	m.mu.Lock()
	var qrCancel context.CancelFunc
	if m.pendingAuth != nil {
		qrCancel = m.pendingAuth.qrCancel
		m.pendingAuth.qrCancel = nil
	}
	m.mu.Unlock()
	if qrCancel != nil {
		qrCancel()
	}
	m.post(func() {
		m.State.AuthLoading.Set(false)
		m.State.AuthError.Set("")
		m.State.AuthQRURL.Set("")
		m.State.AuthStep.Set(domain.AuthStepPhone)
	})
}

func (m *AccountManager) cleanupPendingAuth(pa *pendingAuthSession) {
	if pa == nil {
		return
	}
	if pa.qrCancel != nil {
		pa.qrCancel()
	}
	if pa.cancel != nil {
		pa.cancel()
	}
	if pa.backend != nil {
		_ = pa.backend.Disconnect()
	}
	_ = m.registry.RemoveAccountDir(pa.accountID)
}

func pendingAuthConfigSignature(cfg storage.GlobalConfig) string {
	p := cfg.GlobalProxy
	return fmt.Sprintf("%d|%s|%s|%s|%d|%s|%s|%s",
		cfg.Credentials.APIID, cfg.Credentials.APIHash,
		p.Type, p.Host, p.Port, p.Username, p.Password, p.Secret)
}

func isChanClosed(ch <-chan struct{}) bool {
	if ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (m *AccountManager) ensurePendingAuth(ctx context.Context) (*pendingAuthSession, error) {
	cfg := m.registry.Snapshot()
	cfgSig := pendingAuthConfigSignature(cfg)

	var stale *pendingAuthSession

	m.mu.Lock()
	if m.pendingAuth != nil {
		pa := m.pendingAuth
		if !isChanClosed(pa.connectDone) && pa.cfgSig == cfgSig {
			m.mu.Unlock()
			if err := m.waitPendingAuthConnected(ctx, pa); err != nil {
				return nil, err
			}
			return pa, nil
		}
		stale = pa
		m.pendingAuth = nil
	}

	accID := domain.AccountID(fmt.Sprintf("acc_%d", time.Now().UnixNano()))
	dir, err := m.registry.EnsureAccountDir(accID)
	if err != nil {
		m.mu.Unlock()
		m.cleanupPendingAuth(stale)
		return nil, err
	}
	sess := storage.NewEncryptedSessionFile(m.registry.BaseDir(), dir)
	b, err := m.factory(backend.Config{
		Account:      domain.AccountProfile{ID: accID},
		GlobalProxy:  cfg.GlobalProxy,
		Credentials:  cfg.Credentials,
		SessionStore: sess,
	})
	if err != nil {
		m.mu.Unlock()
		m.cleanupPendingAuth(stale)
		_ = m.registry.RemoveAccountDir(accID)
		return nil, err
	}
	authCtx, cancel := context.WithCancel(m.rootCtx)
	pa := &pendingAuthSession{
		accountID:   accID,
		backend:     b,
		cancel:      cancel,
		connectedCh: make(chan struct{}),
		connectDone: make(chan struct{}),
		cfgSig:      cfgSig,
	}
	m.pendingAuth = pa
	m.mu.Unlock()

	if stale != nil {
		m.cleanupPendingAuth(stale)
	}

	var markConnected sync.Once
	go func() {
		connErr := b.Connect(authCtx, func(ev domain.Event) {
			if ev.Kind == domain.EventConnectionChanged && ev.Connection == domain.ConnConnected {
				markConnected.Do(func() {
					close(pa.connectedCh)
				})
			}
		})
		m.mu.Lock()
		pa.connectErr = connErr
		m.mu.Unlock()
		close(pa.connectDone)
	}()

	if err := m.waitPendingAuthConnected(ctx, pa); err != nil {
		return nil, err
	}
	return pa, nil
}

func (m *AccountManager) waitPendingAuthConnected(ctx context.Context, pa *pendingAuthSession) error {
	select {
	case <-pa.connectDone:
		return m.failPendingAuth(pa)
	default:
	}

	select {
	case <-pa.connectedCh:
		return nil
	case <-pa.connectDone:
		return m.failPendingAuth(pa)
	case <-ctx.Done():
		m.discardPendingAuth(pa)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("连接 Telegram 服务器超时，请检查网络或代理设置")
		}
		return ctx.Err()
	}
}

func (m *AccountManager) failPendingAuth(pa *pendingAuthSession) error {
	m.mu.Lock()
	err := pa.connectErr
	if m.pendingAuth == pa {
		m.pendingAuth = nil
	}
	m.mu.Unlock()
	m.cleanupPendingAuth(pa)
	if err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("连接 Telegram 失败: %w", err)
	}
	return errors.New("MTProto 连接已中断，请重试")
}

func (m *AccountManager) discardPendingAuth(pa *pendingAuthSession) {
	m.mu.Lock()
	isCurrent := m.pendingAuth == pa
	if isCurrent {
		m.pendingAuth = nil
	}
	m.mu.Unlock()
	if isCurrent {
		m.cleanupPendingAuth(pa)
	}
}

// SubmitPhone sends a Telegram verification code for a new account.
func (m *AccountManager) SubmitPhone() {
	phone := strings.TrimSpace(m.State.AuthPhone.Peek())
	if phone == "" {
		m.post(func() {
			m.State.AuthError.Set("请输入有效的国际手机号（例如 +86 13800138000）")
		})
		return
	}
	m.post(func() {
		m.State.AuthLoading.Set(true)
		m.State.AuthError.Set("")
	})
	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 30*time.Second)
		defer cancel()

		pa, err := m.ensurePendingAuth(ctx)
		if err != nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(err.Error())
			})
			return
		}
		info, err := pa.backend.SendCode(ctx, phone)
		if err != nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(err.Error())
			})
			return
		}
		codeLen := info.CodeLength
		if codeLen <= 0 {
			codeLen = 6
		}
		m.mu.Lock()
		if m.pendingAuth == pa {
			pa.phone = phone
			pa.phoneCodeHash = info.PhoneCodeHash
		}
		m.mu.Unlock()

		m.post(func() {
			m.State.AuthLoading.Set(false)
			m.State.AuthCode.Set("")
			m.State.AuthCodeLength.Set(codeLen)
			m.State.AuthCodeHint.Set(info.DeliveryHint)
			m.State.AuthStep.Set(domain.AuthStepCode)
		})
	}()
}

// SubmitAuthCode verifies the OTP code (or transitions to 2FA password step).
func (m *AccountManager) SubmitAuthCode(code string) {
	if code == "" {
		code = m.State.AuthCode.Peek()
	}
	m.post(func() {
		m.State.AuthLoading.Set(true)
		m.State.AuthError.Set("")
	})
	go func() {
		m.mu.Lock()
		pa := m.pendingAuth
		m.mu.Unlock()
		if pa == nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set("登录会话已失效，请重新输入手机号")
				m.State.AuthStep.Set(domain.AuthStepPhone)
			})
			return
		}
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()
		needsPwd, hint, profile, err := pa.backend.SignInCode(ctx, pa.phone, pa.phoneCodeHash, code)
		if err != nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(err.Error())
			})
			return
		}
		if needsPwd {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthPassword.Set("")
				m.State.AuthPasswordHint.Set(hint)
				m.State.AuthStep.Set(domain.AuthStepPassword)
			})
			return
		}
		m.finishLogin(pa, profile)
	}()
}

// SubmitAuthPassword completes 2FA verification for a new account.
func (m *AccountManager) SubmitAuthPassword() {
	pwd := m.State.AuthPassword.Peek()
	m.post(func() {
		m.State.AuthLoading.Set(true)
		m.State.AuthError.Set("")
	})
	go func() {
		m.mu.Lock()
		pa := m.pendingAuth
		m.mu.Unlock()
		if pa == nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set("登录会话已失效")
			})
			return
		}
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()
		profile, err := pa.backend.SignInPassword(ctx, pwd)
		if err != nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(err.Error())
			})
			return
		}
		m.finishLogin(pa, profile)
	}()
}

// StartQRAuth begins QR login inside the auth view/modal, waiting for MTProto connection first
// and handling cross-DC migration, token refresh, and 2FA password prompts.
func (m *AccountManager) StartQRAuth() {
	m.mu.Lock()
	var prevQRCancel context.CancelFunc
	if m.pendingAuth != nil {
		prevQRCancel = m.pendingAuth.qrCancel
		m.pendingAuth.qrCancel = nil
	}
	m.mu.Unlock()
	if prevQRCancel != nil {
		prevQRCancel()
	}

	m.post(func() {
		m.State.AuthStep.Set(domain.AuthStepQR)
		m.State.AuthLoading.Set(true)
		m.State.AuthError.Set("")
		m.State.AuthQRURL.Set("")
	})
	go func() {
		connectCtx, connectCancel := context.WithTimeout(m.rootCtx, 30*time.Second)
		defer connectCancel()

		pa, err := m.ensurePendingAuth(connectCtx)
		if err != nil {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(err.Error())
			})
			return
		}

		qrCtx, qrCancel := context.WithTimeout(m.rootCtx, 3*time.Minute)
		m.mu.Lock()
		if m.pendingAuth != pa {
			m.mu.Unlock()
			qrCancel()
			return
		}
		if pa.qrCancel != nil {
			pa.qrCancel()
		}
		pa.qrCancel = qrCancel
		m.mu.Unlock()
		defer qrCancel()

		needsPwd, hint, profile, err := pa.backend.StartQRLogin(qrCtx, func(url string, _ time.Time) {
			m.post(func() {
				if m.State.AuthStep.Peek() == domain.AuthStepQR {
					m.State.AuthLoading.Set(false)
					m.State.AuthQRURL.Set(url)
				}
			})
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			msg := err.Error()
			if errors.Is(err, context.DeadlineExceeded) {
				msg = "二维码登录已超时，请点击「刷新二维码」重试"
			}
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthError.Set(msg)
			})
			return
		}
		if needsPwd {
			m.post(func() {
				m.State.AuthLoading.Set(false)
				m.State.AuthQRURL.Set("")
				m.State.AuthPassword.Set("")
				m.State.AuthPasswordHint.Set(hint)
				m.State.AuthStep.Set(domain.AuthStepPassword)
			})
			return
		}
		m.finishLogin(pa, profile)
	}()
}

func (m *AccountManager) finishLogin(pa *pendingAuthSession, profile *domain.AccountProfile) {
	if profile == nil {
		return
	}
	profile.ID = pa.accountID
	profile.LastActiveAt = time.Now()
	profile.Connection = domain.ConnSleeping

	m.mu.Lock()
	if m.pendingAuth == pa {
		m.pendingAuth = nil
	}
	// Close the temporary auth-stage connection cleanly; SwitchAccount will connect it as the active runtime.
	if pa.qrCancel != nil {
		pa.qrCancel()
		pa.qrCancel = nil
	}
	if pa.cancel != nil {
		pa.cancel()
	}
	_ = pa.backend.Disconnect()

	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		c.Accounts = append(c.Accounts, *profile)
		c.ActiveAccountID = profile.ID
	})
	_, _ = m.ensureRuntimeLocked(*profile)
	m.mu.Unlock()

	m.refreshAccountListAsync()
	m.post(func() {
		m.State.AuthLoading.Set(false)
		m.State.AuthQRURL.Set("")
		m.State.ShowAddAccount.Set(false)
	})
	m.SwitchAccount(profile.ID)
}

// LogoutAccount logs out and removes one account's isolated directory, then switches to another if available.
func (m *AccountManager) LogoutAccount(id domain.AccountID) {
	m.mu.Lock()
	rt, ok := m.runtimes[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	if rt.DisconnectTimer != nil {
		rt.DisconnectTimer.Stop()
	}
	if rt.Cancel != nil {
		rt.Cancel()
	}
	b := rt.Backend
	cache := rt.Cache
	delete(m.runtimes, id)

	var nextActive domain.AccountID
	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		filtered := make([]domain.AccountProfile, 0, len(c.Accounts))
		for _, a := range c.Accounts {
			if a.ID != id {
				filtered = append(filtered, a)
			}
		}
		c.Accounts = filtered
		if c.ActiveAccountID == id {
			if len(filtered) > 0 {
				c.ActiveAccountID = filtered[0].ID
			} else {
				c.ActiveAccountID = ""
			}
		}
		nextActive = c.ActiveAccountID
	})
	wasActive := m.activeID == id
	if wasActive {
		m.activeID = nextActive
	}
	m.mu.Unlock()

	if cache != nil {
		_ = cache.Close()
	}

	if b != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = b.LogOut(ctx)
			_ = m.registry.RemoveAccountDir(id)
		}()
	} else {
		_ = m.registry.RemoveAccountDir(id)
	}

	m.refreshAccountListAsync()
	if wasActive {
		if nextActive != "" {
			m.SwitchAccount(nextActive)
		} else {
			m.post(func() {
				m.State.ActiveAccountID.Set("")
				m.State.Dialogs.Set(nil)
				m.State.Messages.Set(nil)
				m.State.ActivePeer.Set(domain.PeerKey{})
				m.State.Connection.Set(domain.ConnDisconnected)
				m.State.AuthStep.Set(domain.AuthStepPhone)
			})
		}
	}
}

// SaveSettings persists API credentials and global proxy configuration.
func (m *AccountManager) SaveSettings() {
	apiID, _ := strconv.Atoi(strings.TrimSpace(m.State.APIIDInput.Peek()))
	apiHash := strings.TrimSpace(m.State.APIHashInput.Peek())
	proxyType := domain.ProxyType(strings.TrimSpace(m.State.ProxyTypeInput.Peek()))
	if proxyType == "" {
		proxyType = domain.ProxyNone
	}
	proxyPort, _ := strconv.Atoi(strings.TrimSpace(m.State.ProxyPortInput.Peek()))

	err := m.registry.Update(func(c *storage.GlobalConfig) {
		c.Credentials = domain.APICredentials{APIID: apiID, APIHash: apiHash}
		c.GlobalProxy = domain.ProxyConfig{
			Type:     proxyType,
			Host:     strings.TrimSpace(m.State.ProxyHostInput.Peek()),
			Port:     proxyPort,
			Username: strings.TrimSpace(m.State.ProxyUserInput.Peek()),
			Password: strings.TrimSpace(m.State.ProxyPassInput.Peek()),
		}
		themeMode := domain.NormalizeThemeMode(m.State.ThemeMode.Peek(), false)
		c.ThemeMode = themeMode
		c.DarkMode = themeMode == domain.ThemeDark
		c.CloseToTray = m.State.CloseToTray.Peek()
		c.NotificationsEnabled = m.State.NotificationsEnabled.Peek()
		c.NotificationPreview = m.State.NotificationPreview.Peek()
		c.NotificationSound = m.State.NotificationSound.Peek()
		c.NotificationBadge = m.State.NotificationBadge.Peek()
	})
	m.post(func() {
		if err != nil {
			m.State.SettingsMessage.Set("保存失败：" + err.Error())
		} else {
			m.State.SettingsMessage.Set("已保存配置，正在重新连接…")
		}
	})
	if err == nil && !m.mockMode && m.State.ActiveAccountID.Peek() != "" {
		m.ReconnectActiveAccount()
	}
}

func (m *AccountManager) ensureRuntimeLocked(profile domain.AccountProfile) (*AccountRuntime, error) {
	if existing, ok := m.runtimes[profile.ID]; ok {
		return existing, nil
	}
	dir, err := m.registry.EnsureAccountDir(profile.ID)
	if err != nil {
		return nil, err
	}
	cache, err := storage.OpenAccountCache(dir)
	if err != nil {
		return nil, err
	}
	sess := storage.NewEncryptedSessionFile(m.registry.BaseDir(), dir)
	rt := &AccountRuntime{
		Profile: profile,
		Cache:   cache,
		Session: sess,
	}
	m.runtimes[profile.ID] = rt
	return rt, nil
}

func (m *AccountManager) refreshAccountListAsync() {
	cfg := m.registry.Snapshot()
	m.mu.Lock()
	out := make([]domain.AccountProfile, 0, len(cfg.Accounts))
	for _, acc := range cfg.Accounts {
		var cache *storage.AccountCache
		if rt, ok := m.runtimes[acc.ID]; ok {
			cache = rt.Cache
			acc.Connection = rt.Profile.Connection
			acc.LastUnread = rt.Profile.LastUnread
			if rt.Profile.AvatarPhotoID != 0 {
				acc.AvatarPhotoID = rt.Profile.AvatarPhotoID
				acc.AvatarDCID = rt.Profile.AvatarDCID
				acc.AvatarFileKey = rt.Profile.AvatarFileKey
			}
			if rt.Profile.AvatarLocalPath != "" {
				acc.AvatarLocalPath = rt.Profile.AvatarLocalPath
			}
		}
		if acc.AvatarLocalPath != "" {
			if cache != nil {
				acc.AvatarLocalPath = cache.ResolveMediaPath(acc.AvatarLocalPath)
			} else if info, err := os.Stat(acc.AvatarLocalPath); err != nil || info.IsDir() {
				acc.AvatarLocalPath = ""
			}
		}
		if acc.AvatarLocalPath == "" && acc.AvatarFileKey != "" && cache != nil {
			if cached, found := cache.LookupMedia(acc.AvatarFileKey); found {
				acc.AvatarLocalPath = cached
			}
		}
		if rt, ok := m.runtimes[acc.ID]; ok {
			rt.Profile.AvatarLocalPath = acc.AvatarLocalPath
		}
		out = append(out, acc)
	}
	m.mu.Unlock()

	m.syncBadgeCountFromAccounts(out)
	m.post(func() {
		m.State.Accounts.Set(out)
	})
}

// DataDir returns the root directory where account sessions, settings, and caches are stored.
func (m *AccountManager) DataDir() string {
	if m.registry == nil {
		return ""
	}
	return m.registry.BaseDir()
}

func (m *AccountManager) post(fn func()) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	d := m.dispatcher
	m.mu.Unlock()
	if d != nil {
		d.Post(fn)
	} else {
		fn()
	}
}

// ActiveRuntimeState returns the connection state of a given account (used in tests and status displays).
func (m *AccountManager) AccountConnection(id domain.AccountID) domain.ConnectionState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt, ok := m.runtimes[id]; ok {
		return rt.Profile.Connection
	}
	return domain.ConnDisconnected
}

func sortDialogs(ds []domain.Dialog) {
	slices.SortFunc(ds, func(a, b domain.Dialog) int {
		if a.IsPinned != b.IsPinned {
			if a.IsPinned {
				return -1
			}
			return 1
		}
		if a.IsPinned && b.IsPinned && a.PinnedOrder != b.PinnedOrder {
			if a.PinnedOrder < b.PinnedOrder {
				return -1
			}
			return 1
		}
		if a.LastMessageAt.After(b.LastMessageAt) {
			return -1
		}
		if a.LastMessageAt.Before(b.LastMessageAt) {
			return 1
		}
		return 0
	})
}

func sumUnread(ds []domain.Dialog) int {
	total := 0
	for _, d := range ds {
		if d.IsArchived() || d.IsMuted {
			continue
		}
		if d.UnreadCount > 0 {
			total += d.UnreadCount
		} else if d.UnreadMark {
			total++
		}
	}
	return total
}

func firstPreferredPeer(ds []domain.Dialog) domain.PeerKey {
	for _, d := range ds {
		if !d.IsArchived() {
			return d.Peer
		}
	}
	if len(ds) > 0 {
		return ds[0].Peer
	}
	return domain.PeerKey{}
}

func appendUniqueMessage(list []domain.Message, msg domain.Message) []domain.Message {
	for i := range list {
		if (msg.ID > 0 && list[i].ID == msg.ID) || (msg.RandomID != 0 && list[i].RandomID == msg.RandomID) {
			list[i] = msg
			return list
		}
	}
	return append(list, msg)
}
