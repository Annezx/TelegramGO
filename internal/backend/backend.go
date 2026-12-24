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
	StartQRLogin(ctx context.Context, onToken func(url string, expiresAt time.Time)) (*domain.AccountProfile, error)

	// LogOut terminates the remote Telegram session for this account.
	LogOut(ctx context.Context) error

	// LoadDialogs fetches the account's conversation list.
	LoadDialogs(ctx context.Context, limit int) ([]domain.Dialog, error)

	// LoadHistory fetches messages for a peer, optionally older than offsetID.
	LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error)

	// SendMessage sends a text message and returns the server-confirmed message.
	SendMessage(ctx context.Context, peer domain.PeerKey, text string, replyToID int64, randomID int64) (*domain.Message, error)

	// MarkRead marks messages up to maxID as read in the given peer.
	MarkRead(ctx context.Context, peer domain.PeerKey, maxID int64) error
}

// Config passes per-account runtime dependencies to a Backend Factory.
type Config struct {
	Account      domain.AccountProfile
	GlobalProxy  domain.ProxyConfig
	Credentials  domain.APICredentials
	SessionStore storage.SessionStore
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
