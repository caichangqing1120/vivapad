//go:build windows

package singleinstance

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const mutexAcquireTimeout = 5 * time.Second

var mutexCloseTimeout = 2 * time.Second

var errMutexTimeout = errors.New("singleinstance: timed out waiting for Windows startup mutex")

func platformEndpointPath(configDir string) string {
	return filepath.Join(configDir, "vivapad-ipc.lock")
}

func canonicalEndpointPath(endpoint string) string {
	cleaned := filepath.Clean(endpoint)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	dir := filepath.Dir(cleaned)
	base := filepath.Base(cleaned)
	if resolvedDir := evalExistingAncestorDir(dir); resolvedDir != "" {
		cleaned = filepath.Join(resolvedDir, base)
	}
	return filepath.Clean(cleaned)
}

func evalExistingAncestorDir(dir string) string {
	cur := filepath.Clean(dir)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return dir
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func endpointMutexName(endpoint string) string {
	normalized := strings.ToLower(canonicalEndpointPath(endpoint))
	sum := sha256.Sum256([]byte(normalized))
	return fmt.Sprintf("Local\\VivaPadSingleInstance-%x", sum[:16])
}

// acquireEndpointMutex acquires a per-endpoint Win32 named mutex using
// CreateMutexW + WaitForSingleObject to serialize probe/bind/lockfile writes
// across concurrently launched VivaPad processes.
//
// The calling goroutine is pinned to its OS thread while holding the mutex
// because Win32 mutex ownership is thread-affine.
func acquireEndpointMutex(endpoint string, timeout time.Duration) (func(), error) {
	namePtr, err := windows.UTF16PtrFromString(endpointMutexName(endpoint))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, namePtr)
	if handle == 0 || (err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS)) {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		return nil, fmt.Errorf("singleinstance: CreateMutexW failed: %w", err)
	}

	waitMS := uint32(mutexAcquireTimeout / time.Millisecond)
	if timeout > 0 {
		ms := timeout / time.Millisecond
		if ms <= 0 {
			ms = 1
		}
		if ms >= windows.INFINITE {
			ms = windows.INFINITE - 1
		}
		waitMS = uint32(ms)
	}

	runtime.LockOSThread()
	event, waitErr := windows.WaitForSingleObject(handle, waitMS)
	switch event {
	case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
		var once sync.Once
		return func() {
			once.Do(func() {
				_ = windows.ReleaseMutex(handle)
				_ = windows.CloseHandle(handle)
				runtime.UnlockOSThread()
			})
		}, nil
	case uint32(windows.WAIT_TIMEOUT):
		_ = windows.CloseHandle(handle)
		runtime.UnlockOSThread()
		return nil, errMutexTimeout
	default:
		_ = windows.CloseHandle(handle)
		runtime.UnlockOSThread()
		if waitErr != nil {
			return nil, fmt.Errorf("singleinstance: WaitForSingleObject failed: %w", waitErr)
		}
		return nil, fmt.Errorf("singleinstance: WaitForSingleObject returned 0x%x", event)
	}
}

// WaitHandler accepts a LaunchRequest and returns whether it was accepted plus
// an optional completion channel used by `vp --wait` sessions. When the channel
// closes (target tab closed) or is nil (wait until window exit), the server
// sends "DONE\n" to the waiting client.
type WaitHandler func(LaunchRequest) (bool, <-chan struct{})

// Server listens for secondary VivaPad CLI launches on loopback TCP authenticated by a private token file.
type Server struct {
	endpoint  string
	token     string
	ln        net.Listener
	wg        sync.WaitGroup
	once      sync.Once
	closeCh   chan struct{}
	mu        sync.Mutex
	closing   bool
	waitConns map[net.Conn]struct{}
}

func readLockFile(endpoint string) (port string, token string, ok bool) {
	raw, err := os.ReadFile(endpoint)
	if err != nil {
		return "", "", false
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		return "", "", false
	}
	p := strings.TrimSpace(lines[0])
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 || n > 65535 {
		return "", "", false
	}
	tok := strings.TrimSpace(lines[1])
	if len(tok) < 32 {
		return "", "", false
	}
	return p, tok, true
}

func writeLockFileAtomic(endpoint, port, token string) error {
	dir := filepath.Dir(endpoint)
	file, err := os.CreateTemp(dir, ".vivapad-ipc-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := file.Name()
	defer os.Remove(tmpPath)
	if _, err := file.WriteString(port + "\n" + token + "\n"); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, endpoint)
}

// TrySend attempts to deliver req to a running VivaPad instance described by endpoint.
func TrySend(endpoint string, req LaunchRequest) (bool, error) {
	return send(endpoint, req, false)
}

// TrySendWait delivers req and blocks until the main instance signals that the
// wait session completed (target tab closed or window exited).
func TrySendWait(endpoint string, req LaunchRequest) (bool, error) {
	return send(endpoint, req, true)
}

func send(endpoint string, req LaunchRequest, wait bool) (bool, error) {
	if endpoint == "" {
		return false, nil
	}
	release, err := acquireEndpointMutex(endpoint, mutexAcquireTimeout)
	if err != nil {
		return false, nil
	}
	port, token, ok := readLockFile(endpoint)
	release()
	if !ok {
		return false, nil
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 300*time.Millisecond)
	if err != nil {
		return false, nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	req.Wait = wait
	payload, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	if len(payload)+len(token)+2 > MaxPayloadBytes {
		return false, fmt.Errorf("singleinstance payload too large (%d bytes)", len(payload))
	}
	if _, err := fmt.Fprintf(conn, "%s\n%s\n", token, payload); err != nil {
		return false, nil
	}
	reader := bufio.NewReader(conn)
	ack, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(ack) != "OK" {
		return false, nil
	}
	if !wait {
		return true, nil
	}
	_ = conn.SetDeadline(time.Time{})
	_, _ = reader.ReadString('\n')
	return true, nil
}

// Listen binds an authenticated loopback TCP socket and records it to endpoint.
func Listen(endpoint string, handle func(LaunchRequest) bool) (*Server, error) {
	return ListenWait(endpoint, func(req LaunchRequest) (bool, <-chan struct{}) {
		if handle == nil {
			return true, nil
		}
		return handle(req), nil
	})
}

// ListenWait binds an authenticated loopback TCP socket with wait-session support.
func ListenWait(endpoint string, handle WaitHandler) (*Server, error) {
	if endpoint == "" {
		return nil, errors.New("singleinstance: empty endpoint")
	}
	if err := os.MkdirAll(filepath.Dir(endpoint), 0700); err != nil {
		return nil, err
	}
	release, err := acquireEndpointMutex(endpoint, mutexAcquireTimeout)
	if err != nil {
		return nil, err
	}
	defer release()

	if port, _, ok := readLockFile(endpoint); ok {
		probe, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 200*time.Millisecond)
		if err == nil {
			_ = probe.Close()
			return nil, ErrAlreadyRunning
		}
		_ = os.Remove(endpoint)
	}

	var rnd [32]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(rnd[:])

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, splitErr := net.SplitHostPort(ln.Addr().String())
	if splitErr != nil {
		_ = ln.Close()
		return nil, splitErr
	}
	if err := writeLockFileAtomic(endpoint, port, token); err != nil {
		_ = ln.Close()
		return nil, err
	}

	srv := &Server{endpoint: endpoint, token: token, ln: ln, closeCh: make(chan struct{}), waitConns: make(map[net.Conn]struct{})}
	srv.wg.Add(1)
	go srv.serve(handle)
	return srv, nil
}

func (s *Server) serve(handle WaitHandler) {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn, handle)
	}
}

func (s *Server) handleConn(conn net.Conn, handle WaitHandler) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(io.LimitReader(conn, MaxPayloadBytes))
	tokLine, err := reader.ReadString('\n')
	if err != nil {
		return
	}
	tok := strings.TrimSpace(tokLine)
	if len(tok) != len(s.token) || subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
		return
	}
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	var req LaunchRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	accepted := true
	var done <-chan struct{}
	if handle != nil {
		accepted, done = handle(req)
	}
	// Acknowledge only after the window has accepted the request.
	if !accepted {
		return
	}
	if _, err := conn.Write([]byte("OK\n")); err != nil {
		return
	}
	if !req.Wait {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
		_, _ = conn.Write([]byte("DONE\n"))
		return
	}
	s.waitConns[conn] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waitConns, conn)
		s.mu.Unlock()
	}()
	clientGone := make(chan struct{})
	go func() {
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		close(clientGone)
	}()
	select {
	case <-done:
		s.mu.Lock()
		closing := s.closing
		s.mu.Unlock()
		if closing {
			return
		}
	case <-clientGone:
		return
	case <-s.closeCh:
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
	_, _ = conn.Write([]byte("DONE\n"))
}

// Close stops accepting connections, releases wait sessions, and removes the lock file if still owned by this server.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	s.once.Do(func() {
		s.mu.Lock()
		s.closing = true
		waitConns := make([]net.Conn, 0, len(s.waitConns))
		for conn := range s.waitConns {
			waitConns = append(waitConns, conn)
		}
		s.mu.Unlock()
		close(s.closeCh)
		closeErr = s.ln.Close()
		s.wg.Wait()
		for _, conn := range waitConns {
			_ = conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
			_, _ = conn.Write([]byte("DONE\n"))
			_ = conn.Close()
		}
		if release, err := acquireEndpointMutex(s.endpoint, mutexCloseTimeout); err == nil {
			defer release()
			if _, tok, ok := readLockFile(s.endpoint); !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1 {
				_ = os.Remove(s.endpoint)
			}
			return
		}
		// Never skip token ownership verification when mutex acquisition times out:
		// another VivaPad process may already hold the mutex and own the lockfile.
		if _, tok, ok := readLockFile(s.endpoint); ok && subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1 {
			_ = os.Remove(s.endpoint)
		}
	})
	return closeErr
}
