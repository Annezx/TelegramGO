package gotd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func TestWaitReadyBlocksUntilConnectedOrConnectError(t *testing.T) {
	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_test"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	// Regression check: calling waitReady before Connect starts must NOT immediately return "MTProto 客户端尚未连接".
	errCh := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, werr := c.waitReady(ctx)
		errCh <- werr
	}()

	select {
	case got := <-errCh:
		t.Fatalf("waitReady returned prematurely before Connect started: %v", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Simulate an early connect error closing readyCh before c.api is set.
	c.mu.Lock()
	c.connectErr = errors.New("dial tcp: connection refused")
	close(c.readyCh)
	c.readyClosed = true
	c.mu.Unlock()

	select {
	case got := <-errCh:
		if got == nil || !strings.Contains(got.Error(), "connection refused") {
			t.Fatalf("expected surfaced connect error, got %v", got)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("waitReady did not wake up when connect failed early")
	}
}

func TestBuildBotCallbackRequestAndConvertReplyMarkup(t *testing.T) {
	peer := &tg.InputPeerUser{UserID: 777, AccessHash: 999}

	// 1. Even nil/empty callback payload MUST set Flags bit 0 (data) so Telegram never rejects with 400 DATA_INVALID.
	emptyReq := buildBotCallbackRequest(peer, 42, nil, false)
	var buf bin.Buffer
	if err := emptyReq.Encode(&buf); err != nil {
		t.Fatalf("encode empty callback request: %v", err)
	}
	var decoded tg.MessagesGetBotCallbackAnswerRequest
	if err := decoded.Decode(&buf); err != nil {
		t.Fatalf("decode empty callback request: %v", err)
	}
	if !decoded.Flags.Has(0) || decoded.Game {
		t.Fatalf("expected Data flag set and Game=false for empty callback, got flags=%v game=%v", decoded.Flags, decoded.Game)
	}

	// 2. Binary callback payload round-trips byte-for-byte.
	rawPayload := []byte{0x00, 0x01, 'p', 'a', 'g', 'e', ':', 0xff}
	binReq := buildBotCallbackRequest(peer, 43, rawPayload, false)
	buf.Reset()
	if err := binReq.Encode(&buf); err != nil {
		t.Fatalf("encode binary callback request: %v", err)
	}
	var decodedBin tg.MessagesGetBotCallbackAnswerRequest
	if err := decodedBin.Decode(&buf); err != nil {
		t.Fatalf("decode binary callback request: %v", err)
	}
	if !decodedBin.Flags.Has(0) || !bytes.Equal(decodedBin.Data, rawPayload) {
		t.Fatalf("callback payload mismatch: got %x want %x", decodedBin.Data, rawPayload)
	}

	// 3. Game button sets Game=true without Data flag.
	gameReq := buildBotCallbackRequest(peer, 44, nil, true)
	if !gameReq.Game || gameReq.Flags.Has(0) {
		t.Fatalf("expected Game=true and no Data flag for game button, got flags=%v game=%v", gameReq.Flags, gameReq.Game)
	}

	// 4. convertReplyMarkup handles Callback (binary + empty + RequiresPassword), Game, and Buy buttons.
	markup := &tg.ReplyInlineMarkup{
		Rows: []tg.KeyboardInlineButtonRow{
			{
				Buttons: []tg.KeyboardInlineButton{
					{
						Text: "Binary Callback",
						Type: &tg.InlineButtonTypeCallback{Data: rawPayload},
					},
					{
						Text: "2FA Callback",
						Type: &tg.InlineButtonTypeCallback{RequiresPassword: true, Data: []byte("confirm")},
					},
					{
						Text: "Play",
						Type: &tg.InlineButtonTypeGame{},
					},
					{
						Text: "Pay",
						Type: &tg.InlineButtonTypeBuy{},
					},
				},
			},
		},
	}
	converted := convertReplyMarkup(markup)
	if converted == nil || len(converted.Rows) != 1 || len(converted.Rows[0]) != 4 {
		t.Fatalf("unexpected converted markup: %+v", converted)
	}
	row := converted.Rows[0]
	if row[0].Kind != domain.BtnCallback || !bytes.Equal(row[0].CallbackData, rawPayload) || row[0].RequiresPassword {
		t.Fatalf("unexpected binary callback button: %+v", row[0])
	}
	if row[1].Kind != domain.BtnCallback || !row[1].RequiresPassword || string(row[1].CallbackData) != "confirm" {
		t.Fatalf("unexpected 2FA callback button: %+v", row[1])
	}
	if row[2].Kind != domain.BtnGame {
		t.Fatalf("expected BtnGame, got %+v", row[2])
	}
	if row[3].Kind != domain.BtnBuy {
		t.Fatalf("expected BtnBuy, got %+v", row[3])
	}
}

func TestHandleUpdatesProcessesShortMessageAndShortChatMessage(t *testing.T) {
	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_short_upd"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	botPeer := domain.PeerKey{Type: domain.PeerUser, ID: 88801}
	groupPeer := domain.PeerKey{Type: domain.PeerChat, ID: 99902}
	senderPeer := domain.PeerKey{Type: domain.PeerUser, ID: 77703}
	c.rememberPeer(botPeer, 111, "HelperBot")
	c.rememberPeer(senderPeer, 222, "Alice")

	var events []domain.Event
	c.mu.Lock()
	c.onEvent = func(ev domain.Event) {
		events = append(events, ev)
	}
	c.mu.Unlock()

	if err := c.handleUpdates(context.Background(), &tg.UpdateShortMessage{
		ID:      501,
		UserID:  botPeer.ID,
		Message: "签到成功！当前积分：100",
		Date:    int(time.Now().Unix()),
		ReplyTo: &tg.MessageReplyHeader{ReplyToMsgID: 500},
	}); err != nil {
		t.Fatalf("handleUpdates(UpdateShortMessage): %v", err)
	}

	if err := c.handleUpdates(context.Background(), &tg.UpdateShortChatMessage{
		ID:      601,
		FromID:  senderPeer.ID,
		ChatID:  groupPeer.ID,
		Message: "群内机器人短消息",
		Date:    int(time.Now().Unix()),
	}); err != nil {
		t.Fatalf("handleUpdates(UpdateShortChatMessage): %v", err)
	}

	if len(events) != 2 {
		t.Fatalf("expected 2 EventNewMessage events, got %d", len(events))
	}
	ev1 := events[0]
	if ev1.Kind != domain.EventNewMessage || ev1.Peer != botPeer || ev1.Message == nil {
		t.Fatalf("unexpected short DM event: %+v", ev1)
	}
	if ev1.Message.ID != 501 || ev1.Message.SenderName != "HelperBot" || ev1.Message.ReplyToID != 500 || ev1.Message.Text != "签到成功！当前积分：100" {
		t.Fatalf("unexpected short DM message: %+v", ev1.Message)
	}

	ev2 := events[1]
	if ev2.Kind != domain.EventNewMessage || ev2.Peer != groupPeer || ev2.Message == nil {
		t.Fatalf("unexpected short chat event: %+v", ev2)
	}
	if ev2.Message.ID != 601 || ev2.Message.SenderName != "Alice" || ev2.Message.Text != "群内机器人短消息" {
		t.Fatalf("unexpected short chat message: %+v", ev2.Message)
	}
}

func TestMinEntitiesDoNotPoisonAccessHashAndNonMinPersistToSQLite(t *testing.T) {
	cacheDir := t.TempDir()
	cache, err := storage.OpenAccountCache(cacheDir)
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_min_guard"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		Cache:        cache,
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	chPeer := domain.PeerKey{Type: domain.PeerChannel, ID: 420001}
	userPeer := domain.PeerKey{Type: domain.PeerUser, ID: 520002}

	// 1. Learn real (non-Min) channel & user hashes -> must populate memory AND persist to SQLite.
	c.rememberEntities(tg.Entities{
		Channels: map[int64]*tg.Channel{
			chPeer.ID: {ID: chPeer.ID, AccessHash: 999888777, Title: "Official News", Username: "official_news"},
		},
		Users: map[int64]*tg.User{
			userPeer.ID: {ID: userPeer.ID, AccessHash: 111222333, FirstName: "Alice", Username: "alice_dev"},
		},
	})
	if got := c.resolveAccessHash(chPeer); got != 999888777 {
		t.Fatalf("channel hash = %d, want 999888777", got)
	}
	if got := cache.PeerAccessHash(chPeer); got != 999888777 {
		t.Fatalf("SQLite channel hash = %d, want 999888777", got)
	}
	if got := cache.PeerUsername(chPeer); got != "official_news" {
		t.Fatalf("SQLite channel username = %q, want official_news", got)
	}

	// 2. Subsequent Min entities (e.g. from updates/forwards) MUST NOT overwrite real hashes!
	c.rememberEntities(tg.Entities{
		Channels: map[int64]*tg.Channel{
			chPeer.ID: {ID: chPeer.ID, Min: true, AccessHash: 444444444, Title: "Official News"},
		},
		Users: map[int64]*tg.User{
			userPeer.ID: {ID: userPeer.ID, Min: true, AccessHash: 333333333, FirstName: "Alice"},
		},
	})
	if got := c.resolveAccessHash(chPeer); got != 999888777 {
		t.Fatalf("Min channel poisoned AccessHash: got %d, want 999888777", got)
	}
	if got := c.resolveAccessHash(userPeer); got != 111222333 {
		t.Fatalf("Min user poisoned AccessHash: got %d, want 111222333", got)
	}
	if got := cache.PeerAccessHash(chPeer); got != 999888777 {
		t.Fatalf("Min channel poisoned SQLite AccessHash: got %d, want 999888777", got)
	}

	// 3. dialogFromChatClass with Min=true preserves the known real hash instead of returning the Min hash.
	dlg := c.dialogFromChatClass(&tg.Channel{ID: chPeer.ID, Min: true, AccessHash: 444444444, Title: "Official News"})
	if dlg == nil || dlg.AccessHash != 999888777 {
		t.Fatalf("dialogFromChatClass leaked Min hash: %+v", dlg)
	}

	// 4. A brand-new Client instance after restart resolves the persisted channel hash straight from SQLite.
	c2, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_min_guard"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		Cache:        cache,
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient c2: %v", err)
	}
	if got := c2.resolveAccessHash(chPeer); got != 999888777 {
		t.Fatalf("restarted client failed to recover channel AccessHash from SQLite: got %d", got)
	}
}

func TestUserToProfileExtractsAvatarMetadata(t *testing.T) {
	cache, err := storage.OpenAccountCache(t.TempDir())
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_avatar"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		Cache:        cache,
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	prof := c.userToProfile(&tg.User{
		ID:        778899,
		FirstName: "Alex",
		LastName:  "Chen",
		Username:  "alex_dev",
		Phone:     "8613800138000",
		Photo: &tg.UserProfilePhoto{
			PhotoID: 665544,
			DCID:    5,
		},
	})
	if prof.AvatarPhotoID != 665544 || prof.AvatarDCID != 5 || prof.AvatarFileKey != "avatar_self_778899_665544" {
		t.Fatalf("unexpected avatar metadata extracted by userToProfile: %+v", prof)
	}
	if prof.Phone != "8613800138000" {
		t.Fatalf("expected raw phone 8613800138000, got %q", prof.Phone)
	}

	emptyProf := c.userToProfile(&tg.User{
		ID:        778899,
		FirstName: "Alex",
		Photo:     &tg.UserProfilePhotoEmpty{},
	})
	if emptyProf.AvatarPhotoID != 0 || emptyProf.AvatarFileKey != "" || emptyProf.AvatarLocalPath != "" {
		t.Fatalf("expected empty avatar metadata for UserProfilePhotoEmpty, got %+v", emptyProf)
	}
}

func TestFormatTGUserStatusAndSortContacts(t *testing.T) {
	online, _, label := formatTGUserStatus(&tg.UserStatusOnline{Expires: int(time.Now().Add(time.Minute).Unix())})
	if !online || label != "在线" {
		t.Fatalf("UserStatusOnline got (%v, %q), want (true, 在线)", online, label)
	}
	online, _, label = formatTGUserStatus(&tg.UserStatusRecently{})
	if online || label != "最近在线" {
		t.Fatalf("UserStatusRecently got (%v, %q), want (false, 最近在线)", online, label)
	}

	now := time.Now()
	contacts := []domain.Contact{
		{UserID: 1, FirstName: "Zoe", IsOnline: false, LastSeen: now.Add(-2 * time.Hour)},
		{UserID: 2, FirstName: "Bob", IsOnline: true, LastSeen: now.Add(-5 * time.Minute)},
		{UserID: 3, FirstName: "Amy", IsOnline: false, LastSeen: now.Add(-10 * time.Minute)},
	}
	sortContactsList(contacts)
	if contacts[0].UserID != 2 || contacts[1].UserID != 3 || contacts[2].UserID != 1 {
		t.Fatalf("unexpected sorted contact order: %+v", contacts)
	}
}

func TestDialogFromChatClassMembershipAndJoinHelpers(t *testing.T) {
	cache, err := storage.OpenAccountCache(t.TempDir())
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_join"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		Cache:        cache,
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	// 1. Unjoined public supergroup.
	grp := c.dialogFromChatClass(&tg.Channel{
		ID:                7001,
		AccessHash:        11223344,
		Title:             "Go 开源交流群",
		Username:          "go_open_group",
		Megagroup:         true,
		Left:              true,
		ParticipantsCount: 320,
	})
	if grp == nil || !grp.NotJoined || !grp.IsMegagroup || !grp.IsGroup() || !grp.CanJoin() {
		t.Fatalf("expected unjoined supergroup, got %+v", grp)
	}
	if grp.JoinActionLabel() != "加入群组" {
		t.Fatalf("expected JoinActionLabel '加入群组', got %q", grp.JoinActionLabel())
	}

	// 2. Approval-required unjoined supergroup.
	reqGrp := c.dialogFromChatClass(&tg.Channel{
		ID:          7002,
		AccessHash:  22334455,
		Title:       "审核群组",
		Megagroup:   true,
		Left:        true,
		JoinRequest: true,
	})
	if reqGrp == nil || !reqGrp.JoinRequest || reqGrp.JoinActionLabel() != "申请加入群组" {
		t.Fatalf("expected approval-required supergroup label '申请加入群组', got %+v", reqGrp)
	}

	// 3. Unjoined public broadcast channel.
	ch := c.dialogFromChatClass(&tg.Channel{
		ID:          7003,
		AccessHash:  33445566,
		Title:       "技术公告频道",
		Broadcast:   true,
		Left:        true,
		JoinRequest: false,
	})
	if ch == nil || !ch.NotJoined || !ch.IsBroadcast || !ch.IsChannel() || !ch.CanJoin() || ch.JoinActionLabel() != "加入频道" {
		t.Fatalf("expected unjoined broadcast channel, got %+v", ch)
	}

	// 4. Min channel must not synthesize NotJoined=true from an unreliable min flag.
	minCh := c.dialogFromChatClass(&tg.Channel{
		ID:        7004,
		Min:       true,
		Left:      true,
		Megagroup: true,
		Title:     "Min Supergroup",
	})
	if minCh == nil || minCh.NotJoined {
		t.Fatalf("Min channel must not set NotJoined=true, got %+v", minCh)
	}

	// 5. MTProto join/invite special RPC errors.
	if !isInviteRequestSentError(errors.New("rpcDoRequest: rpc error code 400: INVITE_REQUEST_SENT")) {
		t.Fatalf("expected INVITE_REQUEST_SENT to be detected")
	}
	if !isAlreadyParticipantError(errors.New("rpcDoRequest: rpc error code 400: USER_ALREADY_PARTICIPANT")) {
		t.Fatalf("expected USER_ALREADY_PARTICIPANT to be detected")
	}
}

func TestConvertMessagePopulatesSenderAvatarAndMinUserInputPeer(t *testing.T) {
	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_group_avatars"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		SessionStore: storage.NewEncryptedSessionFile(t.TempDir(), t.TempDir()),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	groupPeer := domain.PeerKey{Type: domain.PeerChannel, ID: 90001}
	c.rememberChannel(&tg.Channel{
		ID:         groupPeer.ID,
		AccessHash: 555666777,
		Title:      "Go Supergroup",
		Megagroup:  true,
	})

	minUser := &tg.User{
		ID:         88001,
		Min:        true,
		AccessHash: 11223344,
		FirstName:  "Bob",
		Photo: &tg.UserProfilePhoto{
			PhotoID: 99887766,
			DCID:    4,
		},
	}
	names := map[int64]string{
		minUser.ID: c.rememberUser(minUser),
	}

	// Min user must NOT pollute accessHashes, but MUST record avatar metadata and MinHash.
	if got := c.resolveAccessHash(domain.PeerKey{Type: domain.PeerUser, ID: minUser.ID}); got != 0 {
		t.Fatalf("expected Min user full accessHash to stay 0, got %d", got)
	}

	converted := c.convertMessage(groupPeer, &tg.Message{
		ID:      321,
		PeerID:  &tg.PeerChannel{ChannelID: groupPeer.ID},
		FromID:  &tg.PeerUser{UserID: minUser.ID},
		Date:    int(time.Now().Unix()),
		Message: "hello group",
	}, names)

	wantSenderPeer := domain.PeerKey{Type: domain.PeerUser, ID: minUser.ID}
	if converted.SenderPeer != wantSenderPeer || converted.SenderID != minUser.ID {
		t.Fatalf("unexpected sender peer/id: peer=%+v id=%d", converted.SenderPeer, converted.SenderID)
	}
	if converted.SenderName != "Bob" {
		t.Fatalf("SenderName = %q, want Bob", converted.SenderName)
	}
	if converted.SenderAvatarPhotoID != 99887766 || converted.SenderAvatarDCID != 4 || converted.SenderAvatarFileKey != "avatar_user_88001_99887766" {
		t.Fatalf("unexpected sender avatar metadata: %+v", converted)
	}
	if converted.SenderAvatarColor == "" {
		t.Fatalf("expected non-empty SenderAvatarColor")
	}

	// Verify avatarInputPeers produces InputPeerUserFromMessage first, then MinHash fallback.
	candidates, err := c.avatarInputPeers(wantSenderPeer)
	if err != nil {
		t.Fatalf("avatarInputPeers: %v", err)
	}
	if len(candidates) < 2 {
		t.Fatalf("expected at least 2 InputPeer candidates (FromMessage + MinHash), got %d: %#v", len(candidates), candidates)
	}
	fromMsg, ok := candidates[0].(*tg.InputPeerUserFromMessage)
	if !ok || fromMsg.UserID != minUser.ID || fromMsg.MsgID != 321 {
		t.Fatalf("expected first candidate to be InputPeerUserFromMessage{UserID:88001, MsgID:321}, got %#v", candidates[0])
	}
	minPeer, ok := candidates[1].(*tg.InputPeerUser)
	if !ok || minPeer.UserID != minUser.ID || minPeer.AccessHash != 11223344 {
		t.Fatalf("expected second candidate to be MinHash InputPeerUser, got %#v", candidates[1])
	}

	// Empty profile photo clears cached avatar photo ID.
	c.rememberUser(&tg.User{
		ID:        minUser.ID,
		FirstName: "Bob",
		Photo:     &tg.UserProfilePhotoEmpty{},
	})
	cleared := c.convertMessage(groupPeer, &tg.Message{
		ID:      322,
		PeerID:  &tg.PeerChannel{ChannelID: groupPeer.ID},
		FromID:  &tg.PeerUser{UserID: minUser.ID},
		Date:    int(time.Now().Unix()),
		Message: "removed avatar",
	}, names)
	if cleared.SenderAvatarPhotoID != 0 || cleared.SenderAvatarFileKey != "" {
		t.Fatalf("expected cleared avatar photo metadata, got photoID=%d key=%q", cleared.SenderAvatarPhotoID, cleared.SenderAvatarFileKey)
	}
}
