package gotd

import (
	"context"
	"strings"

	"github.com/gotd/td/tg"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// LoadDialogFilters fetches the user's Telegram chat folders (messages.getDialogFilters).
// When the account has custom folders, "所有聊天" is preserved in its configured position (or prepended).
func (c *Client) LoadDialogFilters(ctx context.Context) ([]domain.DialogFilter, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesGetDialogFilters(ctx)
	if err != nil {
		return nil, err
	}
	if res == nil || len(res.Filters) == 0 {
		return domain.DefaultDialogFilters(), nil
	}

	out := make([]domain.DialogFilter, 0, len(res.Filters)+1)
	hasAll := false
	customCount := 0

	for _, raw := range res.Filters {
		switch f := raw.(type) {
		case *tg.DialogFilterDefault:
			hasAll = true
			out = append(out, domain.DialogFilter{
				ID:              0,
				Title:           "所有聊天",
				IsDefaultAll:    true,
				ExcludeArchived: true,
			})
		case *tg.DialogFilter:
			title := strings.TrimSpace(f.Title.Text)
			if title == "" {
				continue
			}
			customCount++
			out = append(out, domain.DialogFilter{
				ID:              f.ID,
				Title:           title,
				Emoticon:        f.Emoticon,
				Contacts:        f.Contacts,
				NonContacts:     f.NonContacts,
				Groups:          f.Groups,
				Broadcasts:      f.Broadcasts,
				Bots:            f.Bots,
				ExcludeMuted:    f.ExcludeMuted,
				ExcludeRead:     f.ExcludeRead,
				ExcludeArchived: f.ExcludeArchived,
				PinnedPeers:     c.inputPeersToKeys(f.PinnedPeers),
				IncludePeers:    c.inputPeersToKeys(f.IncludePeers),
				ExcludePeers:    c.inputPeersToKeys(f.ExcludePeers),
			})
		case *tg.DialogFilterChatlist:
			title := strings.TrimSpace(f.Title.Text)
			if title == "" {
				continue
			}
			customCount++
			out = append(out, domain.DialogFilter{
				ID:           f.ID,
				Title:        title,
				Emoticon:     f.Emoticon,
				PinnedPeers:  c.inputPeersToKeys(f.PinnedPeers),
				IncludePeers: c.inputPeersToKeys(f.IncludePeers),
			})
		}
	}

	if customCount == 0 {
		return domain.DefaultDialogFilters(), nil
	}
	if !hasAll {
		allTab := domain.DialogFilter{
			ID:              0,
			Title:           "所有聊天",
			IsDefaultAll:    true,
			ExcludeArchived: true,
		}
		out = append([]domain.DialogFilter{allTab}, out...)
	}
	return out, nil
}

// SetDialogArchived moves peer into Archived Chats (folder_id=1) or back to Main (folder_id=0).
func (c *Client) SetDialogArchived(ctx context.Context, peer domain.PeerKey, archived bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	folderID := domain.PeerFolderMain
	if archived {
		folderID = domain.PeerFolderArchive
	}
	_, err = api.FoldersEditPeerFolders(ctx, []tg.InputFolderPeer{
		{
			Peer:     inputPeer,
			FolderID: folderID,
		},
	})
	return err
}

// ToggleDialogPin pins or unpins peer via messages.toggleDialogPin.
func (c *Client) ToggleDialogPin(ctx context.Context, peer domain.PeerKey, pinned bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	_, err = api.MessagesToggleDialogPin(ctx, &tg.MessagesToggleDialogPinRequest{
		Pinned: pinned,
		Peer:   &tg.InputDialogPeer{Peer: inputPeer},
	})
	return err
}

// SetDialogMuted mutes or unmutes notifications for peer via account.updateNotifySettings.
func (c *Client) SetDialogMuted(ctx context.Context, peer domain.PeerKey, muted bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	var settings tg.InputPeerNotifySettings
	settings.SetSilent(muted)
	if muted {
		settings.SetMuteUntil(2147483647) // Indefinitely muted in MTProto
	} else {
		settings.SetMuteUntil(0)
	}
	_, err = api.AccountUpdateNotifySettings(ctx, &tg.AccountUpdateNotifySettingsRequest{
		Peer:     &tg.InputNotifyPeer{Peer: inputPeer},
		Settings: settings,
	})
	return err
}

// MarkDialogUnread sets or clears the manual unread marker via messages.markDialogUnread.
func (c *Client) MarkDialogUnread(ctx context.Context, peer domain.PeerKey, unread bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	_, err = api.MessagesMarkDialogUnread(ctx, &tg.MessagesMarkDialogUnreadRequest{
		Unread: unread,
		Peer:   &tg.InputDialogPeer{Peer: inputPeer},
	})
	return err
}

// ClearDialogHistory clears message history inside peer via messages.deleteHistory (JustClear=true).
func (c *Client) ClearDialogHistory(ctx context.Context, peer domain.PeerKey, revoke bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	_, err = api.MessagesDeleteHistory(ctx, &tg.MessagesDeleteHistoryRequest{
		JustClear: true,
		Revoke:    revoke,
		Peer:      inputPeer,
		MaxID:     0,
	})
	return err
}

// DeleteOrLeaveDialog deletes a user/basic chat dialog or leaves a channel/supergroup.
func (c *Client) DeleteOrLeaveDialog(ctx context.Context, peer domain.PeerKey, revoke bool) error {
	api, err := c.waitReady(ctx)
	if err != nil {
		return err
	}
	if peer.Type == domain.PeerChannel {
		hash := c.resolveAccessHash(peer)
		_, err = api.ChannelsLeaveChannel(ctx, &tg.InputChannel{
			ChannelID:  peer.ID,
			AccessHash: hash,
		})
		return err
	}
	inputPeer, err := c.toInputPeer(peer)
	if err != nil {
		return err
	}
	_, err = api.MessagesDeleteHistory(ctx, &tg.MessagesDeleteHistoryRequest{
		JustClear: false,
		Revoke:    revoke,
		Peer:      inputPeer,
		MaxID:     0,
	})
	return err
}

func (c *Client) inputPeersToKeys(peers []tg.InputPeerClass) []domain.PeerKey {
	if len(peers) == 0 {
		return nil
	}
	out := make([]domain.PeerKey, 0, len(peers))
	for _, p := range peers {
		switch v := p.(type) {
		case *tg.InputPeerUser:
			key := domain.PeerKey{Type: domain.PeerUser, ID: v.UserID}
			if v.AccessHash != 0 {
				c.rememberPeerFull(key, v.AccessHash, "", "")
			}
			out = append(out, key)
		case *tg.InputPeerChat:
			out = append(out, domain.PeerKey{Type: domain.PeerChat, ID: v.ChatID})
		case *tg.InputPeerChannel:
			key := domain.PeerKey{Type: domain.PeerChannel, ID: v.ChannelID}
			if v.AccessHash != 0 {
				c.rememberPeerFull(key, v.AccessHash, "", "")
			}
			out = append(out, key)
		}
	}
	return out
}
