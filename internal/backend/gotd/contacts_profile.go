package gotd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// LoadContacts fetches the active account's Telegram contacts via contacts.getContacts
// and caches their AccessHashes so clicking any contact starts a conversation immediately.
func (c *Client) LoadContacts(ctx context.Context) ([]domain.Contact, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}

	res, err := api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, err
	}

	modified, ok := res.AsModified()
	if !ok || modified == nil {
		return nil, nil
	}

	users := make(map[int64]*tg.User, len(modified.Users))
	for _, u := range modified.Users {
		if user, ok := u.(*tg.User); ok && user != nil {
			c.rememberUser(user)
			users[user.ID] = user
		}
	}

	contacts := make([]domain.Contact, 0, len(modified.Contacts))
	seen := make(map[int64]bool, len(modified.Contacts))
	for _, item := range modified.Contacts {
		if seen[item.UserID] {
			continue
		}
		u, ok := users[item.UserID]
		if !ok || u == nil || u.Deleted {
			continue
		}
		seen[item.UserID] = true

		isOnline, lastSeen, statusText := formatTGUserStatus(u.Status)
		contact := domain.Contact{
			UserID:      u.ID,
			AccessHash:  u.AccessHash,
			FirstName:   u.FirstName,
			LastName:    u.LastName,
			Username:    u.Username,
			Phone:       u.Phone,
			AvatarColor: pickColor(u.ID),
			IsOnline:    isOnline,
			LastSeen:    lastSeen,
			StatusText:  statusText,
			IsMutual:    item.Mutual,
		}
		if p, ok := u.Photo.(*tg.UserProfilePhoto); ok && p.PhotoID != 0 {
			contact.AvatarPhotoID = p.PhotoID
			contact.AvatarDCID = p.DCID
			contact.AvatarFileKey = fmt.Sprintf("avatar_u_%d_%d", u.ID, p.PhotoID)
			if c.cfg.Cache != nil {
				if cached, found := c.cfg.Cache.LookupMedia(contact.AvatarFileKey); found {
					contact.AvatarLocalPath = cached
				}
			}
		}
		contacts = append(contacts, contact)
	}

	sortContactsList(contacts)
	return contacts, nil
}

// LoadSelfFullProfile retrieves the active account's full user details (including Bio)
// via users.getFullUser(inputUserSelf).
func (c *Client) LoadSelfFullProfile(ctx context.Context) (*domain.AccountProfile, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}

	full, err := api.UsersGetFullUser(ctx, &tg.InputUserSelf{})
	if err != nil {
		return nil, err
	}

	var selfUser *tg.User
	for _, u := range full.Users {
		if user, ok := u.(*tg.User); ok && user != nil {
			if user.Self || (full.FullUser.ID != 0 && user.ID == full.FullUser.ID) {
				selfUser = user
				break
			}
		}
	}
	if selfUser == nil {
		return nil, errors.New("未获取到当前账号用户资料")
	}

	c.rememberUser(selfUser)
	prof := c.userToProfile(selfUser)
	prof.Bio = full.FullUser.About
	if prof.Phone == "" {
		c.mu.RLock()
		prof.Phone = c.cfg.Account.Phone
		c.mu.RUnlock()
	}

	c.mu.Lock()
	c.cfg.Account = prof
	c.mu.Unlock()

	c.emit(domain.Event{Kind: domain.EventProfileUpdated, Profile: &prof})
	return &prof, nil
}

// UpdateSelfProfile updates the active account's name, bio (account.updateProfile),
// and username (account.updateUsername when changed).
func (c *Client) UpdateSelfProfile(ctx context.Context, req domain.ProfileUpdateRequest) (*domain.AccountProfile, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}

	firstName := strings.TrimSpace(req.FirstName)
	lastName := strings.TrimSpace(req.LastName)
	bio := strings.TrimSpace(req.Bio)
	username := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")

	if firstName == "" {
		return nil, errors.New("名字不能为空")
	}

	updateReq := &tg.AccountUpdateProfileRequest{}
	updateReq.SetFirstName(firstName)
	updateReq.SetLastName(lastName)
	updateReq.SetAbout(bio)

	updatedUserClass, err := api.AccountUpdateProfile(ctx, updateReq)
	if err != nil {
		return nil, formatProfileRPCError(err)
	}

	var updatedUser *tg.User
	if u, ok := updatedUserClass.(*tg.User); ok && u != nil {
		updatedUser = u
		c.rememberUser(u)
	}

	currentUsername := ""
	if updatedUser != nil {
		currentUsername = updatedUser.Username
	} else {
		c.mu.RLock()
		currentUsername = c.cfg.Account.Username
		c.mu.RUnlock()
	}

	if !strings.EqualFold(username, currentUsername) {
		uClass, uerr := api.AccountUpdateUsername(ctx, username)
		if uerr != nil && !tgerr.Is(uerr, "USERNAME_NOT_MODIFIED") {
			return nil, formatProfileRPCError(uerr)
		}
		if u, ok := uClass.(*tg.User); ok && u != nil {
			updatedUser = u
			c.rememberUser(u)
		}
	}

	// Re-fetch full user so Bio, Avatar, and server-canonical fields stay 100% consistent.
	if fullProf, ferr := c.LoadSelfFullProfile(ctx); ferr == nil && fullProf != nil {
		return fullProf, nil
	}

	var prof domain.AccountProfile
	if updatedUser != nil {
		prof = c.userToProfile(updatedUser)
	} else {
		c.mu.RLock()
		prof = c.cfg.Account
		c.mu.RUnlock()
		prof.FirstName = firstName
		prof.LastName = lastName
		prof.Username = username
	}
	prof.Bio = bio
	c.mu.Lock()
	c.cfg.Account = prof
	c.mu.Unlock()
	c.emit(domain.Event{Kind: domain.EventProfileUpdated, Profile: &prof})
	return &prof, nil
}

// UpdateSelfAvatar uploads a local image as the active account's Telegram profile photo.
func (c *Client) UpdateSelfAvatar(ctx context.Context, imagePath string) (*domain.AccountProfile, error) {
	api, err := c.waitReady(ctx)
	if err != nil {
		return nil, err
	}
	cleanPath := strings.TrimSpace(imagePath)
	if cleanPath == "" {
		return nil, errors.New("未选择头像图片")
	}
	info, err := os.Stat(cleanPath)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("无法读取头像文件：%v", err)
	}

	inputFile, err := uploader.NewUploader(api).FromPath(ctx, cleanPath)
	if err != nil {
		return nil, fmt.Errorf("上传头像失败：%w", err)
	}

	req := &tg.PhotosUploadProfilePhotoRequest{}
	req.SetFile(inputFile)
	if _, err := api.PhotosUploadProfilePhoto(ctx, req); err != nil {
		return nil, formatProfileRPCError(err)
	}

	prof, err := c.LoadSelfFullProfile(ctx)
	if err != nil {
		return nil, err
	}

	// Seed the uploaded image directly into local avatar cache if not yet cached so UI reflects it immediately.
	if prof.AvatarFileKey != "" && prof.AvatarLocalPath == "" && c.cfg.Cache != nil {
		ext := strings.ToLower(filepath.Ext(cleanPath))
		if ext == "" {
			ext = ".jpg"
		}
		dest := filepath.Join(c.cfg.Cache.MediaDir(), prof.AvatarFileKey+ext)
		if raw, rerr := os.ReadFile(cleanPath); rerr == nil && len(raw) > 0 {
			if werr := os.WriteFile(dest, raw, 0o600); werr == nil {
				_ = c.cfg.Cache.PutMedia(prof.AvatarFileKey, dest, "image/jpeg", int64(len(raw)))
				prof.AvatarLocalPath = dest
				c.mu.Lock()
				c.cfg.Account = *prof
				c.mu.Unlock()
				c.emit(domain.Event{Kind: domain.EventProfileUpdated, Profile: prof})
			}
		}
	}

	return prof, nil
}

func formatTGUserStatus(status tg.UserStatusClass) (online bool, lastSeen time.Time, label string) {
	switch s := status.(type) {
	case *tg.UserStatusOnline:
		return true, time.Now(), "在线"
	case *tg.UserStatusOffline:
		t := time.Unix(int64(s.WasOnline), 0)
		now := time.Now()
		switch {
		case t.Year() == now.Year() && t.YearDay() == now.YearDay():
			return false, t, "最后上线于 " + t.Format("15:04")
		case t.Year() == now.Year() && t.YearDay() == now.YearDay()-1:
			return false, t, "昨日 " + t.Format("15:04")
		default:
			return false, t, "最后上线于 " + t.Format("01-02")
		}
	case *tg.UserStatusRecently:
		return false, time.Time{}, "最近在线"
	case *tg.UserStatusLastWeek:
		return false, time.Time{}, "一周内在线"
	case *tg.UserStatusLastMonth:
		return false, time.Time{}, "一月内在线"
	default:
		return false, time.Time{}, "离线"
	}
}

func formatProfileRPCError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case tgerr.Is(err, "FIRSTNAME_INVALID"):
		return errors.New("名字格式无效")
	case tgerr.Is(err, "ABOUT_TOO_LONG"):
		return errors.New("个人简介过长（普通账号最多 70 个字符）")
	case tgerr.Is(err, "USERNAME_OCCUPIED"):
		return errors.New("该用户名已被占用")
	case tgerr.Is(err, "USERNAME_INVALID"):
		return errors.New("用户名格式无效（需 5-32 位字母、数字或下划线，且不能以数字开头）")
	case tgerr.Is(err, "USERNAME_PURCHASE_AVAILABLE"):
		return errors.New("该用户名需通过 Fragment 平台购买后使用")
	case tgerr.Is(err, "IMAGE_PROCESS_FAILED", "PHOTO_INVALID", "PHOTO_EXT_INVALID", "PHOTO_CROP_SIZE_SMALL"):
		return errors.New("头像图片格式不受支持或尺寸过小，请选择 JPG/PNG 图片")
	default:
		return err
	}
}

func sortContactsList(contacts []domain.Contact) {
	sort.SliceStable(contacts, func(i, j int) bool {
		if contacts[i].IsOnline != contacts[j].IsOnline {
			return contacts[i].IsOnline
		}
		if !contacts[i].LastSeen.Equal(contacts[j].LastSeen) {
			return contacts[i].LastSeen.After(contacts[j].LastSeen)
		}
		return strings.ToLower(contacts[i].DisplayName()) < strings.ToLower(contacts[j].DisplayName())
	})
}
