package gotd

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func TestDetectWallClockSleep(t *testing.T) {
	base := time.Now()
	const tick = 5 * time.Second
	const threshold = 30 * time.Second

	// Normal 5s tick: wall and monotonic both advance 5s -> not asleep.
	if detectWallClockSleep(base.Round(0), base, base.Add(tick), tick, threshold) {
		t.Fatalf("expected normal 5s tick not to be flagged as OS sleep")
	}

	// Linux/POSIX suspend: monotonic pauses (5s), wall clock jumps 2 minutes ahead -> sleep detected.
	if !detectWallClockSleep(base.Add(-2*time.Minute).Round(0), base, base.Add(tick), tick, threshold) {
		t.Fatalf("expected POSIX wall-clock jump ahead of monotonic clock to be detected as sleep")
	}

	// Windows S3/Modern Standby: both wall and monotonic jump 2 minutes between 5s ticks -> sleep detected.
	if !detectWallClockSleep(base.Round(0), base, base.Add(2*time.Minute), tick, threshold) {
		t.Fatalf("expected Windows monotonic jump past tick+threshold to be detected as sleep")
	}

	// Backward NTP wall-clock adjustment: wall jumps backward 2m while monotonic ticks 5s -> not asleep.
	if detectWallClockSleep(base.Add(2*time.Minute).Round(0), base, base.Add(tick), tick, threshold) {
		t.Fatalf("expected backward NTP clock adjustment not to be flagged as OS sleep")
	}
}

func TestRequestTimeoutFor(t *testing.T) {
	readRPCs := []bin.Encoder{
		&tg.MessagesGetDialogsRequest{},
		&tg.MessagesGetHistoryRequest{},
		&tg.UpdatesGetStateRequest{},
		&tg.UpdatesGetDifferenceRequest{},
		&tg.UploadGetFileRequest{},
		&tg.HelpGetConfigRequest{},
	}
	for _, req := range readRPCs {
		if got := requestTimeoutFor(req); got != mtprotoReadReqTimeout {
			t.Fatalf("requestTimeoutFor(%T) = %v, want %v", req, got, mtprotoReadReqTimeout)
		}
	}

	mutationRPCs := []bin.Encoder{
		&tg.MessagesSendMessageRequest{},
		&tg.MessagesSendMediaRequest{},
		&tg.MessagesDeleteMessagesRequest{},
	}
	for _, req := range mutationRPCs {
		if got := requestTimeoutFor(req); got != 0 {
			t.Fatalf("requestTimeoutFor(%T) = %v, want 0 (never duplicate mutations)", req, got)
		}
	}
}

func TestBuildResolverProxyValidationAndHTTPConnectDeadline(t *testing.T) {
	// Direct resolver.
	if r, err := buildResolver(domain.ProxyConfig{Type: domain.ProxyNone}); err != nil || r == nil {
		t.Fatalf("direct resolver failed: r=%v err=%v", r, err)
	}

	// Validation errors for empty proxy host/port.
	if _, err := buildResolver(domain.ProxyConfig{Type: domain.ProxySOCKS5}); err == nil {
		t.Fatalf("expected error for empty SOCKS5 proxy address")
	}
	if _, err := buildResolver(domain.ProxyConfig{Type: domain.ProxyHTTP}); err == nil {
		t.Fatalf("expected error for empty HTTP proxy address")
	}

	// Valid SOCKS5 / HTTP resolvers build cleanly.
	if r, err := buildResolver(domain.ProxyConfig{Type: domain.ProxySOCKS5, Host: "127.0.0.1", Port: 1080}); err != nil || r == nil {
		t.Fatalf("SOCKS5 resolver failed: r=%v err=%v", r, err)
	}
	if r, err := buildResolver(domain.ProxyConfig{Type: domain.ProxyHTTP, Host: "127.0.0.1", Port: 8080}); err != nil || r == nil {
		t.Fatalf("HTTP resolver failed: r=%v err=%v", r, err)
	}

	// 1. Stalled HTTP proxy (accepts TCP but never responds): dialHTTPConnect must honor ctx deadline promptly!
	stalledLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen stalled proxy: %v", err)
	}
	defer stalledLn.Close()
	go func() {
		conn, aerr := stalledLn.Accept()
		if aerr == nil {
			defer conn.Close()
			time.Sleep(5 * time.Second)
		}
	}()

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	conn, err := dialHTTPConnect(ctx, stalledLn.Addr().String(), "149.154.167.50:443", "alice", "secret")
	if err == nil {
		_ = conn.Close()
		t.Fatalf("expected stalled HTTP proxy to time out")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stalled HTTP proxy took too long to fail: %v", elapsed)
	}

	// 2. Healthy HTTP proxy: verifies CONNECT request + Basic Proxy-Authorization and clears deadline on 200 OK.
	okLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ok proxy: %v", err)
	}
	defer okLn.Close()
	gotAuth := make(chan string, 1)
	go func() {
		srv, aerr := okLn.Accept()
		if aerr != nil {
			return
		}
		defer srv.Close()
		req, rerr := http.ReadRequest(bufio.NewReader(srv))
		if rerr != nil {
			return
		}
		gotAuth <- req.Method + " " + req.Host + " " + req.Header.Get("Proxy-Authorization")
		_, _ = srv.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		_, _ = srv.Write([]byte("PING"))
	}()

	okCtx, okCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer okCancel()
	tunnel, err := dialHTTPConnect(okCtx, okLn.Addr().String(), "149.154.167.50:443", "alice", "secret")
	if err != nil {
		t.Fatalf("healthy HTTP proxy CONNECT failed: %v", err)
	}
	defer tunnel.Close()

	select {
	case hdr := <-gotAuth:
		if !strings.HasPrefix(hdr, "CONNECT 149.154.167.50:443 Basic ") {
			t.Fatalf("unexpected CONNECT request: %q", hdr)
		}
	case <-time.After(time.Second):
		t.Fatalf("proxy server did not receive CONNECT request")
	}

	buf := make([]byte, 4)
	if _, err := tunnel.Read(buf); err != nil || string(buf) != "PING" {
		t.Fatalf("expected tunneled payload PING, got %q err=%v", string(buf), err)
	}
}

func TestNewTelegramClientBuildsFreshInstancesAcrossReconnects(t *testing.T) {
	dir := t.TempDir()
	sess := storage.NewEncryptedSessionFile(dir, dir)
	c, err := NewClient(backend.Config{
		Account: domain.AccountProfile{ID: "acc_reconnect_test"},
		Credentials: domain.APICredentials{
			APIID:   12345,
			APIHash: "0123456789abcdef0123456789abcdef",
		},
		SessionStore: sess,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	first, err := c.newTelegramClient(nil, nil)
	if err != nil {
		t.Fatalf("newTelegramClient #1: %v", err)
	}
	second, err := c.newTelegramClient(nil, nil)
	if err != nil {
		t.Fatalf("newTelegramClient #2: %v", err)
	}
	if first == nil || second == nil || first == second {
		t.Fatalf("expected distinct *telegram.Client instances per Connect attempt to avoid ErrClientClosed")
	}
}
