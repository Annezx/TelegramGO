package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func (m *AccountManager) currentSidebarTab() domain.SidebarTab {
	m.mu.Lock()
	tab := m.sidebarTab
	m.mu.Unlock()
	return tab
}

// SetSidebarTab switches the sidebar floating dock view (Contacts / Chats / Account Profile)
// and lazily loads contacts or full self profile when entering those tabs.
func (m *AccountManager) SetSidebarTab(tab domain.SidebarTab) {
	m.mu.Lock()
	m.sidebarTab = tab
	m.mu.Unlock()

	m.post(func() {
		m.State.SidebarTab.Set(tab)
	})
	switch tab {
	case domain.SidebarTabContacts:
		m.LoadContacts(false)
	case domain.SidebarTabProfile:
		m.hydrateProfileFormFromActive()
		m.LoadSelfFullProfile()
	}
}

func (m *AccountManager) hydrateProfileFormFromActive() {
	m.mu.Lock()
	rt := m.runtimes[m.activeID]
	var prof domain.AccountProfile
	hasRT := rt != nil
	if hasRT {
		prof = rt.Profile
	}
	m.mu.Unlock()
	if !hasRT {
		return
	}
	m.post(func() {
		m.State.ProfileFirstName.Set(prof.FirstName)
		m.State.ProfileLastName.Set(prof.LastName)
		m.State.ProfileUsername.Set(prof.Username)
		m.State.ProfileBio.Set(prof.Bio)
		m.State.ProfileError.Set("")
	})
}

// LoadContacts fetches the active account's contact book and prefetches contact avatars.
func (m *AccountManager) LoadContacts(force bool) {
	m.mu.Lock()
	activeID := m.activeID
	rt := m.runtimes[activeID]
	if rt == nil || rt.Backend == nil {
		m.mu.Unlock()
		return
	}
	if m.contactsLoading[activeID] || (!force && m.contactsLoaded[activeID]) {
		m.mu.Unlock()
		return
	}
	m.contactsLoading[activeID] = true
	m.mu.Unlock()

	m.post(func() {
		if m.State.ActiveAccountID.Peek() == activeID {
			m.State.ContactsLoading.Set(true)
			m.State.ContactsError.Set("")
		}
	})

	m.goRun(func() {
		defer func() {
			m.mu.Lock()
			delete(m.contactsLoading, activeID)
			m.mu.Unlock()
		}()

		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()

		contacts, err := rt.Backend.LoadContacts(ctx)
		if err != nil {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == activeID {
					m.State.ContactsLoading.Set(false)
					m.State.ContactsError.Set("加载联系人失败：" + err.Error())
				}
			})
			return
		}

		if rt.Cache != nil {
			for i := range contacts {
				if contacts[i].AccessHash != 0 {
					_ = rt.Cache.SavePeerAccessHash(contacts[i].PeerKey(), contacts[i].AccessHash, contacts[i].DisplayName(), contacts[i].Username)
				}
				if contacts[i].AvatarLocalPath == "" && contacts[i].AvatarFileKey != "" {
					if cached, found := rt.Cache.LookupMedia(contacts[i].AvatarFileKey); found {
						contacts[i].AvatarLocalPath = cached
					}
				}
			}
		}

		m.mu.Lock()
		m.contactsLoaded[activeID] = true
		m.mu.Unlock()

		m.post(func() {
			if m.State.ActiveAccountID.Peek() == activeID {
				m.State.Contacts.Set(contacts)
				m.State.ContactsLoading.Set(false)
				m.State.ContactsError.Set("")
			}
		})

		m.prefetchContactAvatars(activeID, contacts)
	})
}

func (m *AccountManager) prefetchContactAvatars(accountID domain.AccountID, contacts []domain.Contact) {
	if len(contacts) == 0 {
		return
	}
	m.mu.Lock()
	rt := m.runtimes[accountID]
	m.mu.Unlock()
	if rt == nil || rt.Backend == nil || rt.Cache == nil {
		return
	}

	for _, c := range contacts {
		if c.AvatarPhotoID == 0 || c.AvatarLocalPath != "" {
			continue
		}
		fileKey := c.AvatarFileKey
		if fileKey == "" {
			fileKey = fmt.Sprintf("avatar_u_%d_%d", c.UserID, c.AvatarPhotoID)
		}
		if cached, found := rt.Cache.LookupMedia(fileKey); found {
			m.updateContactAvatarPath(accountID, c.UserID, cached)
			continue
		}

		contact := c
		m.goRun(func() {
			select {
			case m.mediaPrefetchSem <- struct{}{}:
				defer func() { <-m.mediaPrefetchSem }()
			case <-m.rootCtx.Done():
				return
			}

			destPath := filepath.Join(rt.Cache.MediaDir(), fileKey+".jpg")
			ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
			defer cancel()
			localPath, err := rt.Backend.DownloadPeerAvatar(ctx, contact.PeerKey(), contact.AvatarPhotoID, contact.AvatarDCID, destPath)
			if err != nil || localPath == "" {
				return
			}
			var sz int64
			if info, serr := os.Stat(localPath); serr == nil {
				sz = info.Size()
			}
			_ = rt.Cache.PutMedia(fileKey, localPath, "image/jpeg", sz)
			m.updateContactAvatarPath(accountID, contact.UserID, localPath)
		})
	}
}

func (m *AccountManager) updateContactAvatarPath(accountID domain.AccountID, userID int64, localPath string) {
	if localPath == "" {
		return
	}
	m.post(func() {
		if m.State.ActiveAccountID.Peek() != accountID {
			return
		}
		list := m.State.Contacts.Peek()
		updated := false
		cp := make([]domain.Contact, len(list))
		copy(cp, list)
		for i := range cp {
			if cp[i].UserID == userID && cp[i].AvatarLocalPath != localPath {
				cp[i].AvatarLocalPath = localPath
				updated = true
			}
		}
		if updated {
			m.State.Contacts.Set(cp)
		}
	})
}

// OpenContactChat opens a direct conversation with the chosen contact immediately in the chat pane,
// creating a dialog entry if one is not yet in the recent dialog list.
func (m *AccountManager) OpenContactChat(contact domain.Contact) {
	peer := contact.PeerKey()
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	activeID := m.activeID
	rt := m.runtimes[activeID]
	m.mu.Unlock()
	if rt != nil && rt.Cache != nil && contact.AccessHash != 0 {
		_ = rt.Cache.SavePeerAccessHash(peer, contact.AccessHash, contact.DisplayName(), contact.Username)
	}

	existing := m.State.Dialogs.Peek()
	found := false
	for _, d := range existing {
		if d.Peer == peer {
			found = true
			break
		}
	}
	if !found {
		dlg := domain.Dialog{
			Peer:            peer,
			AccessHash:      contact.AccessHash,
			Title:           contact.DisplayName(),
			Username:        contact.Username,
			AvatarColor:     contact.AvatarColor,
			AvatarPhotoID:   contact.AvatarPhotoID,
			AvatarDCID:      contact.AvatarDCID,
			AvatarFileKey:   contact.AvatarFileKey,
			AvatarLocalPath: contact.AvatarLocalPath,
			IsOnline:        contact.IsOnline,
			LastMessageAt:   time.Now(),
		}
		next := make([]domain.Dialog, 0, len(existing)+1)
		next = append(next, dlg)
		next = append(next, existing...)
		if rt != nil && rt.Cache != nil {
			_ = rt.Cache.SaveDialogs(next)
		}
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == activeID {
				m.State.Dialogs.Set(next)
			}
		})
	}

	m.SelectPeer(peer)
}

// LoadSelfFullProfile refreshes the active account's full profile (including Bio) from Telegram
// and populates the account profile editor inputs.
func (m *AccountManager) LoadSelfFullProfile() {
	m.mu.Lock()
	activeID := m.activeID
	rt := m.runtimes[activeID]
	m.mu.Unlock()
	if rt == nil || rt.Backend == nil {
		return
	}

	m.post(func() {
		if m.State.ActiveAccountID.Peek() == activeID {
			m.State.ProfileLoading.Set(true)
			m.State.ProfileError.Set("")
		}
	})

	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()

		prof, err := rt.Backend.LoadSelfFullProfile(ctx)
		if err != nil {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == activeID {
					m.State.ProfileLoading.Set(false)
					m.State.ProfileError.Set("获取个人资料失败：" + err.Error())
				}
			})
			return
		}
		if prof != nil {
			m.applySelfProfileSnapshot(activeID, *prof)
		}
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == activeID {
				m.State.ProfileLoading.Set(false)
				if prof != nil && !m.profileSaving.Load() {
					m.State.ProfileFirstName.Set(prof.FirstName)
					m.State.ProfileLastName.Set(prof.LastName)
					m.State.ProfileUsername.Set(prof.Username)
					m.State.ProfileBio.Set(prof.Bio)
				}
			}
		})
	})
}

// SaveSelfProfile validates and submits changes to the active account's FirstName, LastName, Username, and Bio.
func (m *AccountManager) SaveSelfProfile() {
	req := domain.ProfileUpdateRequest{
		FirstName: strings.TrimSpace(m.State.ProfileFirstName.Peek()),
		LastName:  strings.TrimSpace(m.State.ProfileLastName.Peek()),
		Username:  strings.TrimPrefix(strings.TrimSpace(m.State.ProfileUsername.Peek()), "@"),
		Bio:       strings.TrimSpace(m.State.ProfileBio.Peek()),
	}
	if req.FirstName == "" {
		m.post(func() {
			m.State.ProfileNotice.Set("")
			m.State.ProfileError.Set("名字不能为空")
		})
		return
	}
	if !m.profileSaving.CompareAndSwap(false, true) {
		return
	}

	m.mu.Lock()
	activeID := m.activeID
	rt := m.runtimes[activeID]
	m.mu.Unlock()
	if rt == nil || rt.Backend == nil {
		m.profileSaving.Store(false)
		return
	}

	m.post(func() {
		m.State.ProfileSaving.Set(true)
		m.State.ProfileNotice.Set("")
		m.State.ProfileError.Set("")
	})

	m.goRun(func() {
		defer m.profileSaving.Store(false)

		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()

		updated, err := rt.Backend.UpdateSelfProfile(ctx, req)
		if err != nil {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == activeID {
					m.State.ProfileSaving.Set(false)
					m.State.ProfileError.Set("保存失败：" + err.Error())
				}
			})
			return
		}
		if updated != nil {
			m.applySelfProfileSnapshot(activeID, *updated)
		}
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == activeID {
				m.State.ProfileSaving.Set(false)
				if updated != nil {
					m.State.ProfileFirstName.Set(updated.FirstName)
					m.State.ProfileLastName.Set(updated.LastName)
					m.State.ProfileUsername.Set(updated.Username)
					m.State.ProfileBio.Set(updated.Bio)
				}
				m.State.ProfileError.Set("")
				m.State.ProfileNotice.Set("个人资料已更新")
			}
		})
	})
}

// UploadSelfAvatar uploads a local image file as the active account's new profile photo.
func (m *AccountManager) UploadSelfAvatar(imagePath string) {
	cleanPath := strings.TrimSpace(imagePath)
	if cleanPath == "" {
		return
	}
	if !m.profileSaving.CompareAndSwap(false, true) {
		return
	}

	m.mu.Lock()
	activeID := m.activeID
	rt := m.runtimes[activeID]
	m.mu.Unlock()
	if rt == nil || rt.Backend == nil {
		m.profileSaving.Store(false)
		return
	}

	m.post(func() {
		m.State.ProfileSaving.Set(true)
		m.State.ProfileNotice.Set("正在上传新头像…")
		m.State.ProfileError.Set("")
	})

	m.goRun(func() {
		defer m.profileSaving.Store(false)

		ctx, cancel := context.WithTimeout(m.rootCtx, 45*time.Second)
		defer cancel()

		updated, err := rt.Backend.UpdateSelfAvatar(ctx, cleanPath)
		if err != nil {
			m.post(func() {
				if m.State.ActiveAccountID.Peek() == activeID {
					m.State.ProfileSaving.Set(false)
					m.State.ProfileNotice.Set("")
					m.State.ProfileError.Set("更换头像失败：" + err.Error())
				}
			})
			return
		}
		if updated != nil {
			m.applySelfProfileSnapshot(activeID, *updated)
			m.prefetchAccountAvatar(activeID)
		}
		m.post(func() {
			if m.State.ActiveAccountID.Peek() == activeID {
				m.State.ProfileSaving.Set(false)
				m.State.ProfileError.Set("")
				m.State.ProfileNotice.Set("头像已更新")
			}
		})
	})
}

func (m *AccountManager) applySelfProfileSnapshot(accountID domain.AccountID, prof domain.AccountProfile) {
	m.mu.Lock()
	rt := m.runtimes[accountID]
	if rt == nil {
		m.mu.Unlock()
		return
	}
	prevFileKey := rt.Profile.AvatarFileKey
	rt.Profile.FirstName = prof.FirstName
	rt.Profile.LastName = prof.LastName
	rt.Profile.Username = prof.Username
	rt.Profile.Bio = prof.Bio
	if strings.TrimSpace(prof.Phone) != "" {
		rt.Profile.Phone = prof.Phone
	}
	if prof.UserID != 0 {
		rt.Profile.UserID = prof.UserID
	}
	rt.Profile.AvatarPhotoID = prof.AvatarPhotoID
	rt.Profile.AvatarDCID = prof.AvatarDCID
	rt.Profile.AvatarFileKey = prof.AvatarFileKey
	switch {
	case prof.AvatarPhotoID == 0:
		rt.Profile.AvatarLocalPath = ""
	case prof.AvatarLocalPath != "":
		rt.Profile.AvatarLocalPath = prof.AvatarLocalPath
	case prof.AvatarFileKey != prevFileKey:
		rt.Profile.AvatarLocalPath = ""
	}
	if rt.Profile.AvatarLocalPath == "" && rt.Profile.AvatarFileKey != "" && rt.Cache != nil {
		if cached, found := rt.Cache.LookupMedia(rt.Profile.AvatarFileKey); found {
			rt.Profile.AvatarLocalPath = cached
		}
	}
	persisted := rt.Profile
	m.mu.Unlock()

	_ = m.registry.Update(func(c *storage.GlobalConfig) {
		for i := range c.Accounts {
			if c.Accounts[i].ID == accountID {
				c.Accounts[i].FirstName = persisted.FirstName
				c.Accounts[i].LastName = persisted.LastName
				c.Accounts[i].Username = persisted.Username
				c.Accounts[i].Bio = persisted.Bio
				if strings.TrimSpace(persisted.Phone) != "" {
					c.Accounts[i].Phone = persisted.Phone
				}
				if persisted.UserID != 0 {
					c.Accounts[i].UserID = persisted.UserID
				}
				c.Accounts[i].AvatarPhotoID = persisted.AvatarPhotoID
				c.Accounts[i].AvatarDCID = persisted.AvatarDCID
				c.Accounts[i].AvatarFileKey = persisted.AvatarFileKey
				c.Accounts[i].AvatarLocalPath = persisted.AvatarLocalPath
				break
			}
		}
	})
	m.refreshAccountListAsync()
}
