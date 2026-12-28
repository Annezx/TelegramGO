package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type floodAndSingleflightStubBackend struct {
	backend.Backend

	getMsgCalls atomic.Int32
	gate        chan struct{}
	entered     chan struct{}
	enterOnce   sync.Once
	freshRef    []byte
}

func (b *floodAndSingleflightStubBackend) GetMessage(_ context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	n := b.getMsgCalls.Add(1)
	if n == 1 {
		b.enterOnce.Do(func() { close(b.entered) })
		<-b.gate
		return nil, errors.New("rpcDoRequest: rpc error code 420: FLOOD_WAIT_2")
	}
	return &domain.Message{
		ID:   msgID,
		Peer: peer,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileID:        555111,
			AccessHash:    222,
			FileReference: append([]byte(nil), b.freshRef...),
			ThumbSize:     "y",
		},
	}, nil
}

func (b *floodAndSingleflightStubBackend) LoadHistoryWithOffset(_ context.Context, _ domain.PeerKey, _ int64, _ int, _ int) ([]domain.Message, error) {
	return nil, nil
}

func TestFileReferenceSingleflightAndFloodWaitRetry(t *testing.T) {
	prevSleep := floodWaitSleep
	var slept []time.Duration
	var sleepMu sync.Mutex
	floodWaitSleep = func(_ context.Context, d time.Duration) error {
		sleepMu.Lock()
		slept = append(slept, d)
		sleepMu.Unlock()
		return nil
	}
	defer func() { floodWaitSleep = prevSleep }()

	cache, err := storage.OpenAccountCache(t.TempDir())
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	peer := domain.PeerKey{Type: domain.PeerChannel, ID: 3001}
	accID := domain.AccountID("acc_sf")
	expiredRef := []byte("expired_sf_ref")
	freshRef := []byte("fresh_after_flood_wait")

	msg := domain.Message{
		ID:   42,
		Peer: peer,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaPhoto,
			FileID:        555111,
			AccessHash:    222,
			FileReference: expiredRef,
			ThumbSize:     "y",
		},
	}
	if err := cache.SaveMessages(peer, []domain.Message{msg}); err != nil {
		t.Fatalf("SaveMessages: %v", err)
	}

	mgr := &AccountManager{
		State:              NewRootState(),
		dispatcher:         NewSerialDispatcher(),
		activeID:           accID,
		runtimes:           map[domain.AccountID]*AccountRuntime{accID: {Cache: cache}},
		refRefreshInFlight: make(map[string]*fileRefRefreshCall),
	}

	stub := &floodAndSingleflightStubBackend{
		gate:     make(chan struct{}),
		entered:  make(chan struct{}),
		freshRef: freshRef,
	}

	const workers = 4
	results := make([]domain.MediaAttachment, workers)
	oks := make([]bool, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			tried := map[mediaLocatorSig]bool{locatorSig(*msg.Media): true}
			results[idx], oks[idx], errs[idx] = mgr.refreshMessageMediaReference(
				context.Background(), accID, peer, stub, msg, *msg.Media, tried, false,
			)
		}(i)
	}

	// Wait until the single leader enters GetMessage, give other workers a brief window to join singleflight, then release.
	<-stub.entered
	time.Sleep(30 * time.Millisecond)
	close(stub.gate)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if !oks[i] || errs[i] != nil || !bytes.Equal(results[i].FileReference, freshRef) {
			t.Fatalf("worker %d failed: ok=%v err=%v ref=%q", i, oks[i], errs[i], results[i].FileReference)
		}
	}
	// Expect exactly 2 GetMessage calls total (1 initial FLOOD_WAIT_2 + 1 retry), NOT 4*2=8!
	if got := stub.getMsgCalls.Load(); got != 2 {
		t.Fatalf("expected singleflight + flood retry to make 2 GetMessage calls total, got %d", got)
	}
	sleepMu.Lock()
	defer sleepMu.Unlock()
	if len(slept) != 1 || slept[0] < 2*time.Second {
		t.Fatalf("expected one >=2s flood wait backoff sleep, got %v", slept)
	}
}

func TestParseFloodWaitDurationAndFormatMediaDownloadError(t *testing.T) {
	if d, ok := parseFloodWaitDuration(errors.New("rpc error code 420: FLOOD_WAIT_5")); !ok || d != 5*time.Second {
		t.Fatalf("FLOOD_WAIT_5 parse failed: d=%v ok=%v", d, ok)
	}
	if d, ok := parseFloodWaitDuration(errors.New("FLOOD_PREMIUM_WAIT_12")); !ok || d != 12*time.Second {
		t.Fatalf("FLOOD_PREMIUM_WAIT_12 parse failed: d=%v ok=%v", d, ok)
	}
	if _, ok := parseFloodWaitDuration(errors.New("CHANNEL_INVALID")); ok {
		t.Fatalf("expected CHANNEL_INVALID not to parse as flood wait")
	}

	dlErr := errors.New("rpc error code 400: FILE_REFERENCE_EXPIRED")
	if got := formatMediaDownloadError(dlErr); !strings.Contains(got, "原消息可能已被删除或无权访问") {
		t.Fatalf("plain FILE_REFERENCE_EXPIRED error mismatch: %q", got)
	}
	floodWrapped := &fileRefRefreshError{downloadErr: dlErr, refreshErr: errors.New("FLOOD_WAIT_30")}
	if got := formatMediaDownloadError(floodWrapped); !strings.Contains(got, "触发限流") || !strings.Contains(got, "30") {
		t.Fatalf("flood wait wrapped error mismatch: %q", got)
	}
	timeoutWrapped := &fileRefRefreshError{downloadErr: dlErr, refreshErr: context.DeadlineExceeded}
	if got := formatMediaDownloadError(timeoutWrapped); !strings.Contains(got, "超时") {
		t.Fatalf("timeout wrapped error mismatch: %q", got)
	}
}
