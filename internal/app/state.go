package app

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// Dispatcher marshals state updates from background goroutines onto the MyGo UI main thread.
type Dispatcher interface {
	Post(fn func())
}

// WindowController abstracts native desktop window actions so the custom title-bar
// controls work identically on real MyGo windows and inside headless unit tests.
type WindowController interface {
	Minimize()
	ToggleMaximize()
	Close()
}

// TrayWindowController is an optional extension of WindowController for hiding the window
// into the OS system tray, restoring it, and performing a full application quit.
type TrayWindowController interface {
	HideToTray()
	RestoreFromTray()
	QuitApp()
}

// SerialDispatcher serializes callbacks under a mutex to emulate MyGo's single-threaded
// UI main loop in headless non-window unit tests.
type SerialDispatcher struct {
	mu sync.Mutex
}

// NewSerialDispatcher constructs a mutex-serialized test dispatcher.
func NewSerialDispatcher() *SerialDispatcher {
	return &SerialDispatcher{}
}

// Post runs fn exclusively, ensuring MyGo Signals are never accessed concurrently.
func (d *SerialDispatcher) Post(fn func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn()
}

// ChatScrollRequest instructs the chat message List to jump to a target message ID,
// scroll to the latest message, or preserve viewport position when prepending older history.
type ChatScrollRequest struct {
	Seq       uint64
	Peer      domain.PeerKey
	TargetID  int64 // >0: scroll to message with ID >= TargetID at Start; 0: ScrollToEnd (unless HoldPlace)
	HoldPlace bool  // true when prepending older messages so FollowEnd never snaps back to bottom
}

// RootState holds reactive MyGo signals shared across the entire window.
type RootState struct {
	Accounts        *ui.Signal[[]domain.AccountProfile]
	ActiveAccountID *ui.Signal[domain.AccountID]

	// Active account view signals (hydrated immediately from local cache on switch).
	Connection          *ui.Signal[domain.ConnectionState]
	StatusBanner        *ui.Signal[string]
	Dialogs             *ui.Signal[[]domain.Dialog]
	ActivePeer          *ui.Signal[domain.PeerKey]
	Messages            *ui.Signal[[]domain.Message]
	UnreadFirstMsgID    *ui.Signal[int64]
	LoadingOlderHistory *ui.Signal[bool]
	HasMoreHistory      *ui.Signal[bool]
	LoadingNewerHistory *ui.Signal[bool]
	HasNewerHistory     *ui.Signal[bool]
	ChatScrollReq       *ui.Signal[ChatScrollRequest]
	SearchQuery         *ui.Signal[string]
	DialogFilters       *ui.Signal[[]domain.DialogFilter]
	FolderIndex         *ui.Signal[int]
	ViewingArchive      *ui.Signal[bool]
	Draft               *ui.Signal[string]
	ReplyToID           *ui.Signal[int64]
	ReplyPreview        *ui.Signal[string]
	EditingMsgID        *ui.Signal[int64]
	EditingPreview      *ui.Signal[string]
	PendingFilePath     *ui.Signal[string]
	PendingFileName     *ui.Signal[string]
	PendingFileIsImg    *ui.Signal[bool]
	PendingFileIsVideo  *ui.Signal[bool]
	PendingFileThumb    *ui.Signal[string]
	DragFileOver        *ui.Signal[bool]

	// Async decoded bitmap & avatar readiness counters (coalesced notifications avoid full list rebuilds).
	BitmapVersion *ui.Signal[uint64]
	AvatarVersion *ui.Signal[uint64]

	// Overlays & workspace chrome.
	ShowInfoDrawer      *ui.Signal[bool]
	ShowChatSearch      *ui.Signal[bool]
	ChatSearchQuery     *ui.Signal[string]
	HighlightedMsgID    *ui.Signal[int64]
	ActiveBotInfo       *ui.Signal[*domain.BotInfo]
	ReplyKeyboard       *ui.Signal[*domain.ReplyMarkup]
	ShowReplyKeyboard   *ui.Signal[bool]
	BotNotice           *ui.Signal[string]
	BotNoticeSeq        *ui.Signal[int]
	BotAlertOpen        *ui.Signal[bool]
	BotAlertText        *ui.Signal[string]
	InviteModalOpen     *ui.Signal[bool]
	InviteInfo          *ui.Signal[*domain.ChatInviteInfo]
	InviteLoading       *ui.Signal[bool]
	InviteError         *ui.Signal[string]
	JoiningPeer         *ui.Signal[bool]
	LightboxOpen        *ui.Signal[bool]
	LightboxKind        *ui.Signal[domain.MediaKind]
	LightboxPath        *ui.Signal[string]
	LightboxStreamURL   *ui.Signal[string]
	LightboxThumbPath   *ui.Signal[string]
	LightboxTitle       *ui.Signal[string]
	LightboxCaption     *ui.Signal[string]
	LightboxMsgKey      *ui.Signal[int64]
	LightboxDownloading *ui.Signal[bool]
	LightboxProgress    *ui.Signal[float64]
	LightboxError       *ui.Signal[string]
	LightboxDuration    *ui.Signal[float64]
	ShowSettings        *ui.Signal[bool]
	ShowAddAccount      *ui.Signal[bool]
	ShowCloseConfirm    *ui.Signal[bool]
	ThemeMode            *ui.Signal[domain.ThemeMode]
	CloseToTray          *ui.Signal[bool]
	NotificationsEnabled *ui.Signal[bool]
	NotificationPreview  *ui.Signal[bool]
	NotificationSound    *ui.Signal[bool]
	NotificationBadge    *ui.Signal[bool]
	NotificationStatus   *ui.Signal[string]
	SplitSize            *ui.Signal[float32]
	WindowMaximized      *ui.Signal[bool]

	// Auth modal / first-login state.
	AuthStep         *ui.Signal[domain.AuthStep]
	AuthPhone        *ui.Signal[string]
	AuthCode         *ui.Signal[string]
	AuthCodeLength   *ui.Signal[int]
	AuthCodeHint     *ui.Signal[string]
	AuthPassword     *ui.Signal[string]
	AuthPasswordHint *ui.Signal[string]
	AuthQRURL        *ui.Signal[string]
	AuthLoading      *ui.Signal[bool]
	AuthError        *ui.Signal[string]

	// Voice message playback & live microphone recording state.
	PlayingVoiceKey    *ui.Signal[int64]
	PlayingVoiceActive *ui.Signal[bool]
	PlayingVoicePos    *ui.Signal[float64]
	PlayingVoiceDur    *ui.Signal[float64]
	PlayingVoiceSpeed  *ui.Signal[float64]
	RecordingVoice     *ui.Signal[bool]
	RecordingDuration  *ui.Signal[float64]
	RecordingLevels    *ui.Signal[[]float32]

	// Settings form & storage cache signals.
	APIIDInput      *ui.Signal[string]
	APIHashInput    *ui.Signal[string]
	ProxyTypeInput  *ui.Signal[string]
	ProxyHostInput  *ui.Signal[string]
	ProxyPortInput  *ui.Signal[string]
	ProxyUserInput  *ui.Signal[string]
	ProxyPassInput  *ui.Signal[string]
	SettingsMessage *ui.Signal[string]
	CacheStatsText  *ui.Signal[string]
	ClearingCache   *ui.Signal[bool]

	// Sidebar floating navigation dock (Contacts / Chats / Account Settings & Profile).
	SidebarTab         *ui.Signal[domain.SidebarTab]
	Contacts           *ui.Signal[[]domain.Contact]
	ContactsLoading    *ui.Signal[bool]
	ContactsError      *ui.Signal[string]
	ContactSearchQuery *ui.Signal[string]
	ProfileLoading     *ui.Signal[bool]
	ProfileSaving      *ui.Signal[bool]
	ProfileFirstName   *ui.Signal[string]
	ProfileLastName    *ui.Signal[string]
	ProfileUsername    *ui.Signal[string]
	ProfileBio         *ui.Signal[string]
	ProfileNotice      *ui.Signal[string]
	ProfileError       *ui.Signal[string]
}

// NewRootState initializes all MyGo UI signals with sensible defaults.
func NewRootState() *RootState {
	return &RootState{
		Accounts:        ui.NewSignalFunc([]domain.AccountProfile(nil), nil),
		ActiveAccountID: ui.NewSignal(domain.AccountID("")),

		Connection:          ui.NewSignal(domain.ConnDisconnected),
		StatusBanner:        ui.NewSignal(""),
		Dialogs:             ui.NewSignalFunc([]domain.Dialog(nil), nil),
		ActivePeer:          ui.NewSignal(domain.PeerKey{}),
		Messages:            ui.NewSignalFunc([]domain.Message(nil), nil),
		UnreadFirstMsgID:    ui.NewSignal(int64(0)),
		LoadingOlderHistory: ui.NewSignal(false),
		HasMoreHistory:      ui.NewSignal(false),
		LoadingNewerHistory: ui.NewSignal(false),
		HasNewerHistory:     ui.NewSignal(false),
		ChatScrollReq:       ui.NewSignal(ChatScrollRequest{}),
		SearchQuery:         ui.NewSignal(""),
		DialogFilters:       ui.NewSignalFunc(domain.DefaultDialogFilters(), nil),
		FolderIndex:         ui.NewSignal(0),
		ViewingArchive:      ui.NewSignal(false),
		Draft:               ui.NewSignal(""),
		ReplyToID:           ui.NewSignal(int64(0)),
		ReplyPreview:        ui.NewSignal(""),
		EditingMsgID:        ui.NewSignal(int64(0)),
		EditingPreview:      ui.NewSignal(""),
		PendingFilePath:     ui.NewSignal(""),
		PendingFileName:     ui.NewSignal(""),
		PendingFileIsImg:    ui.NewSignal(false),
		PendingFileIsVideo:  ui.NewSignal(false),
		PendingFileThumb:    ui.NewSignal(""),
		DragFileOver:        ui.NewSignal(false),

		BitmapVersion: ui.NewSignal(uint64(0)),
		AvatarVersion: ui.NewSignal(uint64(0)),

		ShowInfoDrawer:      ui.NewSignal(false),
		ShowChatSearch:      ui.NewSignal(false),
		ChatSearchQuery:     ui.NewSignal(""),
		HighlightedMsgID:    ui.NewSignal(int64(0)),
		ActiveBotInfo:       ui.NewSignal[*domain.BotInfo](nil),
		ReplyKeyboard:       ui.NewSignal[*domain.ReplyMarkup](nil),
		ShowReplyKeyboard:   ui.NewSignal(false),
		BotNotice:           ui.NewSignal(""),
		BotNoticeSeq:        ui.NewSignal(0),
		BotAlertOpen:        ui.NewSignal(false),
		BotAlertText:        ui.NewSignal(""),
		InviteModalOpen:     ui.NewSignal(false),
		InviteInfo:          ui.NewSignal[*domain.ChatInviteInfo](nil),
		InviteLoading:       ui.NewSignal(false),
		InviteError:         ui.NewSignal(""),
		JoiningPeer:         ui.NewSignal(false),
		LightboxOpen:        ui.NewSignal(false),
		LightboxKind:        ui.NewSignal(domain.MediaPhoto),
		LightboxPath:        ui.NewSignal(""),
		LightboxStreamURL:   ui.NewSignal(""),
		LightboxThumbPath:   ui.NewSignal(""),
		LightboxTitle:       ui.NewSignal(""),
		LightboxCaption:     ui.NewSignal(""),
		LightboxMsgKey:      ui.NewSignal(int64(0)),
		LightboxDownloading: ui.NewSignal(false),
		LightboxProgress:    ui.NewSignal(0.0),
		LightboxError:       ui.NewSignal(""),
		LightboxDuration:    ui.NewSignal(0.0),
		ShowSettings:        ui.NewSignal(false),
		ShowAddAccount:      ui.NewSignal(false),
		ShowCloseConfirm:    ui.NewSignal(false),
		ThemeMode:            ui.NewSignal(domain.ThemeAuto),
		CloseToTray:          ui.NewSignal(false),
		NotificationsEnabled: ui.NewSignal(true),
		NotificationPreview:  ui.NewSignal(true),
		NotificationSound:    ui.NewSignal(true),
		NotificationBadge:    ui.NewSignal(true),
		NotificationStatus:   ui.NewSignal(""),
		SplitSize:            ui.NewSignal(float32(310)),
		WindowMaximized:      ui.NewSignal(false),

		AuthStep:         ui.NewSignal(domain.AuthStepPhone),
		AuthPhone:        ui.NewSignal(""),
		AuthCode:         ui.NewSignal(""),
		AuthCodeLength:   ui.NewSignal(6),
		AuthCodeHint:     ui.NewSignal(""),
		AuthPassword:     ui.NewSignal(""),
		AuthPasswordHint: ui.NewSignal(""),
		AuthQRURL:        ui.NewSignal(""),
		AuthLoading:      ui.NewSignal(false),
		AuthError:        ui.NewSignal(""),

		PlayingVoiceKey:    ui.NewSignal(int64(0)),
		PlayingVoiceActive: ui.NewSignal(false),
		PlayingVoicePos:    ui.NewSignal(0.0),
		PlayingVoiceDur:    ui.NewSignal(0.0),
		PlayingVoiceSpeed:  ui.NewSignal(1.0),
		RecordingVoice:     ui.NewSignal(false),
		RecordingDuration:  ui.NewSignal(0.0),
		RecordingLevels:    ui.NewSignalFunc([]float32(nil), nil),

		APIIDInput:      ui.NewSignal(""),
		APIHashInput:    ui.NewSignal(""),
		ProxyTypeInput:  ui.NewSignal(string(domain.ProxyNone)),
		ProxyHostInput:  ui.NewSignal(""),
		ProxyPortInput:  ui.NewSignal(""),
		ProxyUserInput:  ui.NewSignal(""),
		ProxyPassInput:  ui.NewSignal(""),
		SettingsMessage: ui.NewSignal(""),
		CacheStatsText:  ui.NewSignal("本地媒体缓存：正在统计…"),
		ClearingCache:   ui.NewSignal(false),

		SidebarTab:         ui.NewSignal(domain.SidebarTabChats),
		Contacts:           ui.NewSignalFunc([]domain.Contact(nil), nil),
		ContactsLoading:    ui.NewSignal(false),
		ContactsError:      ui.NewSignal(""),
		ContactSearchQuery: ui.NewSignal(""),
		ProfileLoading:     ui.NewSignal(false),
		ProfileSaving:      ui.NewSignal(false),
		ProfileFirstName:   ui.NewSignal(""),
		ProfileLastName:    ui.NewSignal(""),
		ProfileUsername:    ui.NewSignal(""),
		ProfileBio:         ui.NewSignal(""),
		ProfileNotice:      ui.NewSignal(""),
		ProfileError:       ui.NewSignal(""),
	}
}

// FolderFromIndex converts the segmented tab index into a domain.DialogFolder.
func FolderFromIndex(idx int) domain.DialogFolder {
	switch idx {
	case 1:
		return domain.FolderDirect
	case 2:
		return domain.FolderGroups
	case 3:
		return domain.FolderChannels
	case 4:
		return domain.FolderUnread
	default:
		return domain.FolderAll
	}
}
