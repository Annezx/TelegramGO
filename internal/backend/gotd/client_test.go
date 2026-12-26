package gotd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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
