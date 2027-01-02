package kf6

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tenebraemiles/tenebraefy/internal/fsutil"
)

const instanceHandshakeTimeout = 500 * time.Millisecond

// localInstanceServer enforces a single running instance using a loopback TCP
// socket authenticated by a per-user 256-bit random token stored in lockPath.
type localInstanceServer struct {
	lockPath string
	listener net.Listener
	closeMu  sync.Mutex
	closed   bool
}

// startOrActivateInstance tries to signal an existing instance recorded in
// lockPath. If an active instance acknowledges the handshake, activated is
// true and srv is nil. Otherwise a new listener is bound and lockPath is
// updated atomically.
func startOrActivateInstance(lockPath string, onActivate func()) (srv *localInstanceServer, activated bool, err error) {
	if tryActivateExisting(lockPath) {
		return nil, true, nil
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, false, err
	}

	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		_ = ln.Close()
		return nil, false, err
	}
	token := hex.EncodeToString(tokenBytes[:])
	port := ln.Addr().(*net.TCPAddr).Port

	if err := writeInstanceLock(lockPath, port, token); err != nil {
		_ = ln.Close()
		return nil, false, err
	}

	s := &localInstanceServer{
		lockPath: lockPath,
		listener: ln,
	}
	go s.serve(token, onActivate)
	return s, false, nil
}

func (s *localInstanceServer) serve(token string, onActivate func()) {
	expected := []byte(token)
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(time.Now().Add(instanceHandshakeTimeout))
			line, err := bufio.NewReader(io.LimitReader(c, 128)).ReadString('\n')
			if err != nil {
				return
			}
			got := []byte(strings.TrimSpace(line))
			if len(got) == len(expected) && subtle.ConstantTimeCompare(got, expected) == 1 {
				_, _ = io.WriteString(c, "OK\n")
				if onActivate != nil {
					onActivate()
				}
			}
		}(conn)
	}
}

func (s *localInstanceServer) Close() {
	if s == nil {
		return
	}
	s.closeMu.Lock()
	if s.closed {
		s.closeMu.Unlock()
		return
	}
	s.closed = true
	s.closeMu.Unlock()
	_ = s.listener.Close()
	_ = os.Remove(s.lockPath)
}

func tryActivateExisting(lockPath string) bool {
	f, err := os.Open(lockPath)
	if err != nil {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, 256))
	_ = f.Close()
	if err != nil {
		return false
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return false
	}
	port, err := strconv.Atoi(fields[0])
	if err != nil || port <= 0 || port > 65535 {
		return false
	}
	token := fields[1]
	if len(token) != 64 {
		return false
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), instanceHandshakeTimeout)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(instanceHandshakeTimeout))

	if _, err := io.WriteString(conn, token+"\n"); err != nil {
		return false
	}
	reply, err := bufio.NewReader(io.LimitReader(conn, 16)).ReadString('\n')
	return err == nil && strings.TrimSpace(reply) == "OK"
}

func writeInstanceLock(lockPath string, port int, token string) error {
	return fsutil.WriteFileAtomic(lockPath, []byte(fmt.Sprintf("%d %s\n", port, token)))
}
