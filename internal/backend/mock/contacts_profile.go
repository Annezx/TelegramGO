package mock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func (c *Client) seedContacts() {
	now := time.Now()
	switch c.account.ID {
	case "acc_work":
		c.contacts = []domain.Contact{
			{
				UserID:        2002,
				AccessHash:    200299,
				FirstName:     "Egoist",
				Username:      "egoist",
				Phone:         "+819012345678",
				AvatarColor:   "#8B5CF6",
				AvatarPhotoID: 8802002,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_2002_8802002",
				IsOnline:      true,
				LastSeen:      now,
				StatusText:    "在线",
				IsMutual:      true,
			},
			{
				UserID:        2010,
				AccessHash:    201099,
				FirstName:     "Maya",
				LastName:      "Lin",
				Username:      "maya_design",
				Phone:         "+8613900139000",
				AvatarColor:   "#EC4899",
				AvatarPhotoID: 8802010,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_2010_8802010",
				IsOnline:      true,
				LastSeen:      now.Add(-2 * time.Minute),
				StatusText:    "在线",
				IsMutual:      true,
			},
			{
				UserID:        2011,
				AccessHash:    201199,
				FirstName:     "Kenji",
				LastName:      "Sato",
				Username:      "kenji_go",
				Phone:         "+818011112222",
				AvatarColor:   "#10B981",
				AvatarPhotoID: 8802011,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_2011_8802011",
				IsOnline:      false,
				LastSeen:      now.Add(-25 * time.Minute),
				StatusText:    "最后上线于 " + now.Add(-25*time.Minute).Format("15:04"),
				IsMutual:      true,
			},
			{
				UserID:        2012,
				AccessHash:    201299,
				FirstName:     "Sophia",
				LastName:      "Wang",
				Username:      "sophia_pm",
				Phone:         "+85291234567",
				AvatarColor:   "#F59E0B",
				AvatarPhotoID: 8802012,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_2012_8802012",
				IsOnline:      false,
				LastSeen:      now.Add(-4 * time.Hour),
				StatusText:    "最近在线",
				IsMutual:      false,
			},
		}
	case "acc_personal":
		c.contacts = []domain.Contact{
			{
				UserID:        3001,
				AccessHash:    300199,
				FirstName:     "Mia",
				LastName:      "Zhou",
				Username:      "mia_photo",
				Phone:         "+14155550101",
				AvatarColor:   "#EC4899",
				AvatarPhotoID: 8803001,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_3001_8803001",
				IsOnline:      true,
				LastSeen:      now,
				StatusText:    "在线",
				IsMutual:      true,
			},
			{
				UserID:        3010,
				AccessHash:    301099,
				FirstName:     "Liam",
				LastName:      "Chen",
				Username:      "liam_coffee",
				Phone:         "+14155550188",
				AvatarColor:   "#0EA5E9",
				AvatarPhotoID: 8803010,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_3010_8803010",
				IsOnline:      false,
				LastSeen:      now.Add(-40 * time.Minute),
				StatusText:    "最近在线",
				IsMutual:      true,
			},
		}
	default:
		c.contacts = []domain.Contact{
			{
				UserID:        4001,
				AccessHash:    400199,
				FirstName:     "Telegram",
				LastName:      "Support",
				Username:      "telegram",
				AvatarColor:   "#2AABEE",
				AvatarPhotoID: 8804001,
				AvatarDCID:    5,
				AvatarFileKey: "avatar_u_4001_8804001",
				IsOnline:      true,
				LastSeen:      now,
				StatusText:    "在线",
				IsMutual:      false,
			},
		}
	}
}

// LoadContacts returns the mock account's contact list sorted with online contacts first.
func (c *Client) LoadContacts(_ context.Context) ([]domain.Contact, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]domain.Contact, len(c.contacts))
	copy(out, c.contacts)
	if c.cache != nil {
		for i := range out {
			if out[i].AvatarLocalPath == "" && out[i].AvatarFileKey != "" {
				if cached, ok := c.cache.LookupMedia(out[i].AvatarFileKey); ok {
					out[i].AvatarLocalPath = cached
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsOnline != out[j].IsOnline {
			return out[i].IsOnline
		}
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		return strings.ToLower(out[i].DisplayName()) < strings.ToLower(out[j].DisplayName())
	})
	return out, nil
}

// LoadSelfFullProfile returns the mock account's current full profile including Bio.
func (c *Client) LoadSelfFullProfile(_ context.Context) (*domain.AccountProfile, error) {
	c.mu.Lock()
	prof := c.account
	c.mu.Unlock()
	return &prof, nil
}

// UpdateSelfProfile validates and applies profile updates for the mock account.
func (c *Client) UpdateSelfProfile(_ context.Context, req domain.ProfileUpdateRequest) (*domain.AccountProfile, error) {
	firstName := strings.TrimSpace(req.FirstName)
	lastName := strings.TrimSpace(req.LastName)
	bio := strings.TrimSpace(req.Bio)
	username := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")

	if firstName == "" {
		return nil, errors.New("名字不能为空")
	}
	if utf8.RuneCountInString(bio) > 70 {
		return nil, errors.New("个人简介过长（普通账号最多 70 个字符）")
	}
	if username != "" && !isValidTelegramUsername(username) {
		return nil, errors.New("用户名格式无效（需 5-32 位字母、数字或下划线，且不能以数字开头）")
	}

	c.mu.Lock()
	c.account.FirstName = firstName
	c.account.LastName = lastName
	c.account.Bio = bio
	c.account.Username = username
	prof := c.account
	cb := c.onEvent
	c.mu.Unlock()

	if cb != nil {
		cp := prof
		cb(domain.Event{AccountID: cp.ID, Kind: domain.EventProfileUpdated, Profile: &cp})
	}
	return &prof, nil
}

// UpdateSelfAvatar copies a chosen image into the account's media cache and updates the mock avatar.
func (c *Client) UpdateSelfAvatar(_ context.Context, imagePath string) (*domain.AccountProfile, error) {
	cleanPath := strings.TrimSpace(imagePath)
	if cleanPath == "" {
		return nil, errors.New("未选择头像图片")
	}
	raw, err := os.ReadFile(cleanPath)
	if err != nil || len(raw) == 0 {
		return nil, fmt.Errorf("无法读取头像文件：%v", err)
	}

	c.mu.Lock()
	c.account.AvatarPhotoID++
	if c.account.AvatarPhotoID < 990010 {
		c.account.AvatarPhotoID = 990010
	}
	c.account.AvatarDCID = 5
	c.account.AvatarFileKey = fmt.Sprintf("avatar_self_%d_%d", c.account.UserID, c.account.AvatarPhotoID)
	fileKey := c.account.AvatarFileKey
	cache := c.cache
	c.mu.Unlock()

	dest := cleanPath
	if cache != nil {
		ext := strings.ToLower(filepath.Ext(cleanPath))
		if ext == "" {
			ext = ".png"
		}
		candidate := filepath.Join(cache.MediaDir(), fileKey+ext)
		if err := os.MkdirAll(filepath.Dir(candidate), 0o700); err == nil {
			if err := os.WriteFile(candidate, raw, 0o600); err == nil {
				_ = cache.PutMedia(fileKey, candidate, "image/png", int64(len(raw)))
				dest = candidate
			}
		}
	}

	c.mu.Lock()
	c.account.AvatarLocalPath = dest
	prof := c.account
	cb := c.onEvent
	c.mu.Unlock()

	if cb != nil {
		cp := prof
		cb(domain.Event{AccountID: cp.ID, Kind: domain.EventProfileUpdated, Profile: &cp})
	}
	return &prof, nil
}

func isValidTelegramUsername(u string) bool {
	if len(u) < 5 || len(u) > 32 {
		return false
	}
	if u[0] >= '0' && u[0] <= '9' {
		return false
	}
	if u[0] == '_' || u[len(u)-1] == '_' {
		return false
	}
	for i := 0; i < len(u); i++ {
		ch := u[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}
