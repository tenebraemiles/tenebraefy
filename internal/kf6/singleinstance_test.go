package kf6

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalInstanceSingleInstanceHandshake(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "instance.lock")

	var activated atomic.Int32
	done := make(chan struct{}, 1)
	srv, alreadyRunning, err := startOrActivateInstance(lockPath, func() {
		activated.Add(1)
		select {
		case done <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("startOrActivateInstance first: %v", err)
	}
	if alreadyRunning || srv == nil {
		t.Fatalf("expected new server, got alreadyRunning=%v srv=%v", alreadyRunning, srv)
	}
	defer srv.Close()

	// A wrong token must be rejected without invoking onActivate.
	data, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("reading lock: %v", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		t.Fatalf("unexpected lock contents: %q", string(data))
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%s", fields[0]), time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_, _ = conn.Write([]byte(strings.Repeat("0", 64) + "\n"))
	_ = conn.Close()
	time.Sleep(50 * time.Millisecond)
	if got := activated.Load(); got != 0 {
		t.Fatalf("wrong token triggered activate (%d times)", got)
	}

	// Second legitimate launch activates the first instance.
	srv2, alreadyRunning, err := startOrActivateInstance(lockPath, nil)
	if err != nil {
		t.Fatalf("startOrActivateInstance second: %v", err)
	}
	if !alreadyRunning || srv2 != nil {
		t.Fatalf("expected alreadyRunning=true, srv=nil; got %v, %v", alreadyRunning, srv2)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for activation callback")
	}
	if got := activated.Load(); got != 1 {
		t.Fatalf("activated = %d, want 1", got)
	}

	// Closing the first instance allows a subsequent launch to recover cleanly.
	srv.Close()
	srv3, alreadyRunning, err := startOrActivateInstance(lockPath, nil)
	if err != nil {
		t.Fatalf("startOrActivateInstance after close: %v", err)
	}
	if alreadyRunning || srv3 == nil {
		t.Fatalf("expected fresh server after close")
	}
	srv3.Close()
}
