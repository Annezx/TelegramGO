package domain

// BotCommand represents a single slash command exposed by a Telegram bot.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// BotMenuButtonKind describes the bot's primary menu button behavior beside the composer.
type BotMenuButtonKind string

const (
	BotMenuDefault  BotMenuButtonKind = "default"
	BotMenuCommands BotMenuButtonKind = "commands"
	BotMenuWebView  BotMenuButtonKind = "webview"
)

// BotMenuButton describes a bot's custom menu button (e.g., command menu or Mini App launcher).
type BotMenuButton struct {
	Kind BotMenuButtonKind `json:"kind"`
	Text string            `json:"text,omitempty"`
	URL  string            `json:"url,omitempty"`
}

// BotInfo holds resolved bot metadata, available slash commands, and optional Mini App menu button.
type BotInfo struct {
	UserID      int64          `json:"user_id,omitempty"`
	Username    string         `json:"username,omitempty"`
	Description string         `json:"description,omitempty"`
	Commands    []BotCommand   `json:"commands,omitempty"`
	MenuButton  *BotMenuButton `json:"menu_button,omitempty"`
}

// KeyboardButtonKind identifies the action triggered by a bot inline or reply keyboard button.
type KeyboardButtonKind string

const (
	BtnText         KeyboardButtonKind = "text"
	BtnCallback     KeyboardButtonKind = "callback"
	BtnURL          KeyboardButtonKind = "url"
	BtnWebView      KeyboardButtonKind = "webview"
	BtnCopy         KeyboardButtonKind = "copy"
	BtnSwitchInline KeyboardButtonKind = "switch_inline"
	BtnUserProfile  KeyboardButtonKind = "user_profile"
	BtnGame         KeyboardButtonKind = "game"
	BtnBuy          KeyboardButtonKind = "buy"
	BtnDisabled     KeyboardButtonKind = "disabled"
)

// KeyboardButtonStyle maps Telegram Layer 200+ colored bot button styles.
type KeyboardButtonStyle string

const (
	BtnStyleDefault KeyboardButtonStyle = ""
	BtnStylePrimary KeyboardButtonStyle = "primary"
	BtnStyleSuccess KeyboardButtonStyle = "success"
	BtnStyleDanger  KeyboardButtonStyle = "danger"
)

// KeyboardButton represents one button inside an inline keyboard or bottom reply keyboard.
type KeyboardButton struct {
	Text             string              `json:"text"`
	Kind             KeyboardButtonKind  `json:"kind"`
	Style            KeyboardButtonStyle `json:"style,omitempty"`
	URL              string              `json:"url,omitempty"`
	CallbackData     []byte              `json:"callback_data,omitempty"`
	RequiresPassword bool                `json:"requires_password,omitempty"`
	CopyText         string              `json:"copy_text,omitempty"`
	SwitchQuery      string              `json:"switch_query,omitempty"`
	SwitchSamePeer   bool                `json:"switch_same_peer,omitempty"`
	UserID           int64               `json:"user_id,omitempty"`
}

// KeyboardRow is one horizontal row of bot buttons.
type KeyboardRow []KeyboardButton

// ReplyMarkupKind differentiates inline buttons, custom reply keyboards, and keyboard hide directives.
type ReplyMarkupKind string

const (
	MarkupNone       ReplyMarkupKind = ""
	MarkupInline     ReplyMarkupKind = "inline"
	MarkupReply      ReplyMarkupKind = "reply"
	MarkupHide       ReplyMarkupKind = "hide"
	MarkupForceReply ReplyMarkupKind = "force_reply"
)

// ReplyMarkup stores a message's bot inline keyboard or reply keyboard layout.
type ReplyMarkup struct {
	Kind        ReplyMarkupKind `json:"kind"`
	Rows        []KeyboardRow   `json:"rows,omitempty"`
	Resize      bool            `json:"resize,omitempty"`
	SingleUse   bool            `json:"single_use,omitempty"`
	Persistent  bool            `json:"persistent,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
}

// BotCallbackResult holds the bot server's answer to an inline callback button click.
type BotCallbackResult struct {
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
	Alert   bool   `json:"alert,omitempty"`
}

// ChatInviteInfo describes a previewed private group/channel invite link (t.me/+... or tg://join).
type ChatInviteInfo struct {
	Hash              string  `json:"hash"`
	Title             string  `json:"title"`
	About             string  `json:"about,omitempty"`
	ParticipantsCount int     `json:"participants_count,omitempty"`
	IsChannel         bool    `json:"is_channel,omitempty"`
	IsBroadcast       bool    `json:"is_broadcast,omitempty"`
	RequestNeeded     bool    `json:"request_needed,omitempty"`
	AlreadyJoined     bool    `json:"already_joined,omitempty"`
	Dialog            *Dialog `json:"dialog,omitempty"`
}
