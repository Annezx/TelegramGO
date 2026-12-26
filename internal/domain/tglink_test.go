package domain

import "testing"

func TestParseTGLinkVariants(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantKind  TGLinkKind
		wantUser  string
		wantPost  int64
		wantChan  int64
		wantUID   int64
		wantHash  string
		wantStart string
		wantText  string
		wantHost  string
		wantPort  int
	}{
		{
			name:     "tme username",
			raw:      "https://t.me/telegramgo_dev",
			wantKind: TGLinkResolve,
			wantUser: "telegramgo_dev",
		},
		{
			name:     "schemeless tme post",
			raw:      "t.me/go_mtproto_news/302",
			wantKind: TGLinkResolve,
			wantUser: "go_mtproto_news",
			wantPost: 302,
		},
		{
			name:      "tme bot start param",
			raw:       "https://t.me/tg_helper_bot?start=welcome_m4",
			wantKind:  TGLinkResolve,
			wantUser:  "tg_helper_bot",
			wantStart: "welcome_m4",
		},
		{
			name:      "tg resolve scheme",
			raw:       "tg://resolve?domain=BotFather&post=42&start=ref123",
			wantKind:  TGLinkResolve,
			wantUser:  "BotFather",
			wantPost:  42,
			wantStart: "ref123",
		},
		{
			name:     "tme plus invite",
			raw:      "https://t.me/+AbCdEf_12345",
			wantKind: TGLinkJoinInvite,
			wantHash: "AbCdEf_12345",
		},
		{
			name:     "tme legacy joinchat",
			raw:      "https://telegram.me/joinchat/XYZ987hash",
			wantKind: TGLinkJoinInvite,
			wantHash: "XYZ987hash",
		},
		{
			name:     "tg join scheme",
			raw:      "tg://join?invite=SecretHash88",
			wantKind: TGLinkJoinInvite,
			wantHash: "SecretHash88",
		},
		{
			name:     "tme private channel post",
			raw:      "https://t.me/c/2003/302",
			wantKind: TGLinkPrivatePost,
			wantChan: 2003,
			wantPost: 302,
		},
		{
			name:     "tg privatepost scheme",
			raw:      "tg://privatepost?channel=189001&post=55",
			wantKind: TGLinkPrivatePost,
			wantChan: 189001,
			wantPost: 55,
		},
		{
			name:     "tg user id",
			raw:      "tg://user?id=2002",
			wantKind: TGLinkUserID,
			wantUID:  2002,
		},
		{
			name:     "tme share url",
			raw:      "https://t.me/share/url?url=https%3A%2F%2Fmygo.run&text=Hello+MyGo",
			wantKind: TGLinkShare,
			wantText: "Hello MyGo",
		},
		{
			name:     "tg socks proxy",
			raw:      "tg://socks?server=127.0.0.1&port=1080&user=u&pass=p",
			wantKind: TGLinkProxy,
			wantHost: "127.0.0.1",
			wantPort: 1080,
		},
		{
			name:     "bare mention",
			raw:      "@egoist",
			wantKind: TGLinkResolve,
			wantUser: "egoist",
		},
		{
			name:     "tme phone number",
			raw:      "https://t.me/+8613800138000",
			wantKind: TGLinkPhone,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseTGLink(tc.raw)
			if !ok {
				t.Fatalf("ParseTGLink(%q) returned ok=false", tc.raw)
			}
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind=%q, want %q", got.Kind, tc.wantKind)
			}
			if tc.wantUser != "" && got.Username != tc.wantUser {
				t.Fatalf("Username=%q, want %q", got.Username, tc.wantUser)
			}
			if tc.wantPost != 0 && got.PostID != tc.wantPost {
				t.Fatalf("PostID=%d, want %d", got.PostID, tc.wantPost)
			}
			if tc.wantChan != 0 && got.ChannelID != tc.wantChan {
				t.Fatalf("ChannelID=%d, want %d", got.ChannelID, tc.wantChan)
			}
			if tc.wantUID != 0 && got.UserID != tc.wantUID {
				t.Fatalf("UserID=%d, want %d", got.UserID, tc.wantUID)
			}
			if tc.wantHash != "" && got.InviteHash != tc.wantHash {
				t.Fatalf("InviteHash=%q, want %q", got.InviteHash, tc.wantHash)
			}
			if tc.wantStart != "" && got.StartParam != tc.wantStart {
				t.Fatalf("StartParam=%q, want %q", got.StartParam, tc.wantStart)
			}
			if tc.wantText != "" && got.Text != tc.wantText {
				t.Fatalf("Text=%q, want %q", got.Text, tc.wantText)
			}
			if tc.wantHost != "" {
				if got.Proxy == nil || got.Proxy.Host != tc.wantHost || got.Proxy.Port != tc.wantPort {
					t.Fatalf("Proxy=%+v, want %s:%d", got.Proxy, tc.wantHost, tc.wantPort)
				}
			}
		})
	}

	// Non-TG external URLs must return ok=false so they open in the system browser.
	for _, ext := range []string{"https://mygo.run", "https://github.com/Annezx/TelegramGO", "hello world"} {
		if _, ok := ParseTGLink(ext); ok {
			t.Fatalf("expected ParseTGLink(%q) to return false", ext)
		}
	}
}
