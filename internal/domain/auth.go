package domain

import "time"

// AuthStep tracks the current stage of a Telegram login flow.
type AuthStep string

const (
	AuthStepPhone      AuthStep = "phone"
	AuthStepCode       AuthStep = "code"
	AuthStepPassword   AuthStep = "password"
	AuthStepQR         AuthStep = "qr"
	AuthStepAuthorized AuthStep = "authorized"
)

// APICredentials holds Telegram developer API ID and API Hash from my.telegram.org.
type APICredentials struct {
	APIID   int    `json:"api_id"`
	APIHash string `json:"api_hash"`
}

// Valid reports whether credentials have been populated.
func (c APICredentials) Valid() bool {
	return c.APIID > 0 && c.APIHash != ""
}

// SentCodeInfo holds metadata returned by Telegram auth.sendCode.
type SentCodeInfo struct {
	PhoneCodeHash string
	CodeLength    int
	DeliveryHint  string
}

// AuthState describes the active login session state for adding or signing in an account.
type AuthState struct {
	AccountID     AccountID
	Step          AuthStep
	Phone         string
	PhoneCodeHash string
	CodeLength    int
	DeliveryHint  string
	PasswordHint  string
	QRTokenURL    string
	QRExpiresAt   time.Time
	Loading       bool
	Error         string
}
