package backend

import (
	"context"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

// Backend abstracts Telegram protocol operations so AccountManager and the MyGo UI
// work identically against real gotd/td MTProto or the offline multi-account Mock backend.
type Backend interface {
	// Connect starts the account's MTProto transport and update loop until ctx is canceled.
	Connect(ctx context.Context, onEvent func(domain.Event)) error

	// Disconnect stops the active connection cleanly (used when switching accounts under active-only keep-alive).
	Disconnect() error

	// SendCode initiates phone number login and returns the hash, expected code length, and delivery hint.
	SendCode(ctx context.Context, phone string) (domain.SentCodeInfo, error)

	// SignInCode verifies the OTP code. If 2FA is enabled, needsPassword is true.
	SignInCode(ctx context.Context, phone, phoneCodeHash, code string) (needsPassword bool, hint string, profile *domain.AccountProfile, err error)

	// SignInPassword completes 2FA SRP verification.
	SignInPassword(ctx context.Context, password string) (*domain.AccountProfile, error)

	// StartQRLogin starts Telegram QR login, invoking onToken whenever the QR URL refreshes.
	// If the account has 2FA enabled, needsPassword is true and passwordHint holds the server hint.
	StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (needsPassword bool, passwordHint string, profile *domain.AccountProfile, err error)

	// LogOut terminates the remote Telegram session for this account.
	LogOut(ctx context.Context) error

	// LoadDialogs fetches the account's conversation list.
	LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error)

	// LoadHistory fetches messages for a peer, optionally older than offsetID.
	LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error)

	// LoadHistoryWithOffset fetches chronological messages using MTProto OffsetID + AddOffset semantics
	// (negative addOffset shifts toward newer messages for unread-anchor windows and downward pagination).
	LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error)

	// SendMessage sends a text message and returns the server-confirmed message.
	SendMessage(ctx context.Context, peer domain.PeerKey, text string, replyToID int64, randomID int64) (*domain.Message, error)

	// EditMessage edits an existing outgoing message's text.
	EditMessage(ctx context.Context, peer domain.PeerKey, msgID int64, text string) (*domain.Message, error)

	// DeleteMessages deletes one or more messages in a peer.
	DeleteMessages(ctx context.Context, peer domain.PeerKey, msgIDs []int64, revoke bool) error

	// SendMedia uploads a local image or file and sends it as a media message with optional caption.
	SendMedia(ctx context.Context, peer domain.PeerKey, filePath string, caption string, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error)

	// SendVoice uploads an Ogg Opus voice recording with duration and 5-bit waveform metadata.
	SendVoice(ctx context.Context, peer domain.PeerKey, filePath string, durationSec float64, waveform []byte, replyToID int64, randomID int64, onProgress func(float64)) (*domain.Message, error)

	// DownloadMedia downloads a message media attachment to destPath, reporting progress in [0, 1].
	DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error)

	// DownloadThumbnail downloads a lightweight preview thumbnail (e.g., video poster frame) to destPath.
	DownloadThumbnail(ctx context.Context, media domain.MediaAttachment, destPath string) (string, error)

	// DownloadPeerAvatar downloads a peer's profile photo (small square JPEG/PNG) to destPath.
	DownloadPeerAvatar(ctx context.Context, peer domain.PeerKey, photoID int64, dcID int, destPath string) (string, error)

	// LoadBotInfo fetches bot slash commands and menu button info for a bot user or group/channel with bots.
	LoadBotInfo(ctx context.Context, peer domain.PeerKey) (*domain.BotInfo, error)

	// PressInlineCallback invokes messages.getBotCallbackAnswer for an inline keyboard callback or game button.
	PressInlineCallback(ctx context.Context, peer domain.PeerKey, msgID int64, data []byte, isGame bool) (*domain.BotCallbackResult, error)

	// GetMessage fetches the latest server snapshot of a single message (including updated inline keyboard markup).
	GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error)

	// StartBot launches a bot conversation with an optional deep-link start parameter.
	StartBot(ctx context.Context, botPeer domain.PeerKey, startParam string) error

	// ResolveUsername resolves a public @username or t.me/<username> into a Dialog.
	ResolveUsername(ctx context.Context, username string) (*domain.Dialog, error)

	// CheckChatInvite inspects a private chat/channel invite link hash (t.me/+hash or tg://join).
	CheckChatInvite(ctx context.Context, hash string) (*domain.ChatInviteInfo, error)

	// ImportChatInvite joins a private chat/channel using its invite hash and returns the joined Dialog.
	ImportChatInvite(ctx context.Context, hash string) (*domain.Dialog, error)

	// JoinPeer joins a public group/supergroup/channel via channels.joinChannel.
	// When administrator approval is required (INVITE_REQUEST_SENT), pendingApproval is true with err == nil.
	JoinPeer(ctx context.Context, peer domain.PeerKey) (dlg *domain.Dialog, pendingApproval bool, err error)

	// GetPeerDialogInfo fetches live group/channel metadata including membership (Left/NotJoined),
	// megagroup vs broadcast classification, join-request flag, and participant count.
	GetPeerDialogInfo(ctx context.Context, peer domain.PeerKey) (*domain.Dialog, error)

	// MarkRead marks messages up to maxID as read in the given peer.
	MarkRead(ctx context.Context, peer domain.PeerKey, maxID int64) error

	// LoadDialogFilters fetches the user's custom Telegram chat folder tabs (messages.getDialogFilters).
	LoadDialogFilters(ctx context.Context) ([]domain.DialogFilter, error)

	// SetDialogArchived moves a dialog into (folder_id=1) or out of (folder_id=0) Archived Chats.
	SetDialogArchived(ctx context.Context, peer domain.PeerKey, archived bool) error

	// ToggleDialogPin pins or unpins a dialog in its current folder.
	ToggleDialogPin(ctx context.Context, peer domain.PeerKey, pinned bool) error

	// SetDialogMuted mutes or unmutes notifications for a dialog.
	SetDialogMuted(ctx context.Context, peer domain.PeerKey, muted bool) error

	// MarkDialogUnread sets or clears the manual unread mark on a dialog.
	MarkDialogUnread(ctx context.Context, peer domain.PeerKey, unread bool) error

	// ClearDialogHistory clears message history inside a dialog without deleting the chat entry.
	ClearDialogHistory(ctx context.Context, peer domain.PeerKey, revoke bool) error

	// DeleteOrLeaveDialog deletes a direct/basic chat or leaves a channel/supergroup.
	DeleteOrLeaveDialog(ctx context.Context, peer domain.PeerKey, revoke bool) error

	// LoadContacts fetches the active account's Telegram contact list (contacts.getContacts).
	LoadContacts(ctx context.Context) ([]domain.Contact, error)

	// LoadSelfFullProfile fetches the active account's full profile including Bio (users.getFullUser).
	LoadSelfFullProfile(ctx context.Context) (*domain.AccountProfile, error)

	// UpdateSelfProfile updates the active account's first name, last name, bio, and username.
	UpdateSelfProfile(ctx context.Context, req domain.ProfileUpdateRequest) (*domain.AccountProfile, error)

	// UpdateSelfAvatar uploads a new profile photo for the active account.
	UpdateSelfAvatar(ctx context.Context, imagePath string) (*domain.AccountProfile, error)
}

// MediaChunkReader is optionally implemented by backends that support aligned random-access
// chunk reads (MTProto upload.getFile) for progressive "download-while-playing" video streaming.
type MediaChunkReader interface {
	ReadMediaChunk(ctx context.Context, media domain.MediaAttachment, offset int64, limit int) ([]byte, error)
}

// Config passes per-account runtime dependencies to a Backend Factory.
type Config struct {
	Account      domain.AccountProfile
	GlobalProxy  domain.ProxyConfig
	Credentials  domain.APICredentials
	SessionStore storage.SessionStore
	Cache        *storage.AccountCache
}

// EffectiveProxy resolves the proxy configuration for this account.
func (c Config) EffectiveProxy() domain.ProxyConfig {
	if c.Account.Proxy.OverrideGlobal {
		return c.Account.Proxy
	}
	return c.GlobalProxy
}

// Factory constructs a Backend instance for a single account.
type Factory func(cfg Config) (Backend, error)
