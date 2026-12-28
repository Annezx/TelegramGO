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
			name: "raw Telegram digits get leading plus",
			acc:  domain.AccountProfile{FirstName: "Lin", Username: "lin_life", Phone: "8613800138000", Connection: domain.ConnSleeping},
			want: "+8613800138000",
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
