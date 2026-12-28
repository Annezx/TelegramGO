package tgview

import (
	"testing"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func TestAccountSubtitleShowsPhoneInsteadOfUsername(t *testing.T) {
	cases := []struct {
		name string
		acc  domain.AccountProfile
		want string
	}{
		{
			name: "formatted phone preferred over username",
			acc:  domain.AccountProfile{FirstName: "Alex", Username: "alex_dev", Phone: "+86 138 0013 8000", Connection: domain.ConnConnected},
			want: "+86 138 0013 8000",
		},
		{
			name: "raw 2-digit country code China gets + and space",
			acc:  domain.AccountProfile{FirstName: "Lin", Username: "lin_life", Phone: "8613800138000", Connection: domain.ConnSleeping},
			want: "+86 13800138000",
		},
		{
			name: "plus without space China gets space after country code",
			acc:  domain.AccountProfile{FirstName: "Lin", Username: "lin_life", Phone: "+8613800138000", Connection: domain.ConnSleeping},
			want: "+86 13800138000",
		},
		{
			name: "1-digit country code US gets + and space",
			acc:  domain.AccountProfile{FirstName: "Sam", Username: "sam_us", Phone: "14155550199", Connection: domain.ConnConnected},
			want: "+1 4155550199",
		},
		{
			name: "1-digit country code Russia gets + and space",
			acc:  domain.AccountProfile{FirstName: "Ivan", Username: "ivan_ru", Phone: "79123456789", Connection: domain.ConnConnected},
			want: "+7 9123456789",
		},
		{
			name: "3-digit country code Hong Kong gets + and space",
			acc:  domain.AccountProfile{FirstName: "Mei", Username: "mei_hk", Phone: "85291234567", Connection: domain.ConnConnected},
			want: "+852 91234567",
		},
		{
			name: "3-digit country code Taiwan gets + and space",
			acc:  domain.AccountProfile{FirstName: "Wei", Username: "wei_tw", Phone: "+886912345678", Connection: domain.ConnConnected},
			want: "+886 912345678",
		},
		{
			name: "3-digit Telegram Fragment anonymous 888 number gets + and space",
			acc:  domain.AccountProfile{FirstName: "Anon", Username: "anon_tg", Phone: "88801234567", Connection: domain.ConnConnected},
			want: "+888 01234567",
		},
		{
			name: "2-digit country code UK gets + and space",
			acc:  domain.AccountProfile{FirstName: "Kate", Username: "kate_uk", Phone: "447700900123", Connection: domain.ConnConnected},
			want: "+44 7700900123",
		},
		{
			name: "missing phone falls back to connection status rather than username",
			acc:  domain.AccountProfile{FirstName: "NoPhone", Username: "hidden_user", Phone: "", Connection: domain.ConnConnected},
			want: "活跃在线",
		},
	}
	for _, tc := range cases {
		if got := accountSubtitle(tc.acc); got != tc.want {
			t.Fatalf("%s: accountSubtitle() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
