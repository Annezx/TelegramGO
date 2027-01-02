package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/Annezx/TelegramGO/internal/app"
)

// desktopNotificationService bridges app.NotificationService with MyGo's native OS
// desktop notifications, taskbar/dock unread badges, and window attention flashing.
type desktopNotificationService struct {
	win            *mygo.Window
	supported      bool
	sendersEnabled bool
	stopped        atomic.Bool

	mu     sync.Mutex
	active map[string]*mygo.Notification
}

var _ app.NotificationService = (*desktopNotificationService)(nil)

func newDesktopNotificationService(win *mygo.Window) *desktopNotificationService {
	return &desktopNotificationService{
		win:            win,
		supported:      mygo.NotificationsSupported(),
		sendersEnabled: mygo.NotificationSendersSupported(),
		active:         make(map[string]*mygo.Notification),
	}
}

func (s *desktopNotificationService) Supported() bool {
	return !s.stopped.Load() && s.supported
}

func (s *desktopNotificationService) Notify(ctx context.Context, n app.SystemNotification) error {
	if s.stopped.Load() {
		return context.Canceled
	}
	if !s.supported {
		return errors.New("desktop notifications unsupported")
	}

	opts := mygo.NotificationOptions{
		ID:       n.ID,
		Group:    n.Group,
		Title:    n.Title,
		Subtitle: n.Subtitle,
		Body:     n.Body,
		Silent:   n.Silent,
		Level:    mygo.NotificationActive,
		Image:    n.Image,
	}
	if s.sendersEnabled && n.SenderID != "" && len(n.Image) > 0 {
		opts.Sender = &mygo.NotificationSender{
			ID:     n.SenderID,
			Name:   n.SenderName,
			Avatar: n.Image,
		}
		// macOS Communication Notifications display Sender.Avatar as the leading person avatar;
		// omit Image so the avatar is not duplicated as a trailing attachment thumbnail.
		opts.Image = nil
	}

	note := mygo.NewNotification(opts)
	s.mu.Lock()
	s.active[note.ID()] = note
	s.mu.Unlock()

	err := note.ShowContext(ctx)
	if err != nil {
		s.mu.Lock()
		if s.active[note.ID()] == note {
			delete(s.active, note.ID())
		}
		s.mu.Unlock()
		if errors.Is(err, mygo.ErrNotificationsDenied) {
			return app.ErrNotificationsDenied
		}
		return err
	}

	if s.win != nil && !s.stopped.Load() && s.win.IsVisible() && !s.win.IsFocused() {
		s.win.FlashFrame(true)
	}
	return nil
}

func (s *desktopNotificationService) Remove(id string) {
	if id == "" || s.stopped.Load() || !s.supported {
		return
	}
	s.mu.Lock()
	note := s.active[id]
	delete(s.active, id)
	s.mu.Unlock()
	if note != nil {
		note.Close()
		return
	}
	mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
}

func (s *desktopNotificationService) ClearAll() {
	if s.stopped.Load() || !s.supported {
		return
	}
	s.mu.Lock()
	clear(s.active)
	s.mu.Unlock()
	mygo.ClearNotifications()
}

func (s *desktopNotificationService) SetBadgeCount(count int) {
	if s.stopped.Load() {
		return
	}
	if count < 0 {
		count = 0
	}
	mygo.App.SetBadgeCount(count)
}

// Shutdown clears OS badge counts and delivered notifications before the MyGo loop exits.
func (s *desktopNotificationService) Shutdown() {
	if s.stopped.Swap(true) {
		return
	}
	mygo.App.SetBadgeCount(0)
	if s.supported {
		s.mu.Lock()
		clear(s.active)
		s.mu.Unlock()
		mygo.ClearNotifications()
	}
}
