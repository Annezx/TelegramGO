package domain

// EventKind identifies asynchronous updates pushed from a Telegram backend to the app layer.
type EventKind string

const (
	EventConnectionChanged EventKind = "connection_changed"
	EventDialogsSynced     EventKind = "dialogs_synced"
	EventNewMessage        EventKind = "new_message"
	EventMessageConfirmed  EventKind = "message_confirmed"
	EventMessagesRead      EventKind = "messages_read"
	EventProfileUpdated    EventKind = "profile_updated"
	EventQRTokenUpdated    EventKind = "qr_token_updated"
)

// Event is emitted by a Backend implementation and routed by AccountManager to the UI thread.
type Event struct {
	AccountID  AccountID
	Kind       EventKind
	Connection ConnectionState
	ErrorText  string
	Peer       PeerKey
	Dialogs    []Dialog
	Message    *Message
	LocalID    int64
	NewMsgID   int64
	Status     SendStatus
	Profile    *AccountProfile
	QRTokenURL string
}
