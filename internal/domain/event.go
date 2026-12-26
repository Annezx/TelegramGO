package domain

// EventKind identifies asynchronous updates pushed from a Telegram backend to the app layer.
type EventKind string

const (
	EventConnectionChanged   EventKind = "connection_changed"
	EventDialogsSynced       EventKind = "dialogs_synced"
	EventDialogFiltersSynced EventKind = "dialog_filters_synced"
	EventNewMessage          EventKind = "new_message"
	EventMessageEdited       EventKind = "message_edited"
	EventMessagesDeleted     EventKind = "messages_deleted"
	EventMessageConfirmed    EventKind = "message_confirmed"
	EventMessagesRead        EventKind = "messages_read"
	EventOutboxRead          EventKind = "outbox_read"
	EventProfileUpdated      EventKind = "profile_updated"
	EventQRTokenUpdated      EventKind = "qr_token_updated"
)

// Event is emitted by a Backend implementation and routed by AccountManager to the UI thread.
type Event struct {
	AccountID     AccountID
	Kind          EventKind
	Connection    ConnectionState
	ErrorText     string
	Peer          PeerKey
	Dialogs       []Dialog
	DialogFilters []DialogFilter
	Message       *Message
	MessageIDs    []int64
	MaxReadID     int64
	LocalID       int64
	NewMsgID      int64
	Status        SendStatus
	Profile       *AccountProfile
	QRTokenURL    string
}
