//go:build unix

package singleinstance

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func platformEndpointPath(configDir string) string {
	candidate := filepath.Join(configDir, "vp.sock")
	if len(candidate) <= 96 {
		return candidate
	}
	sum := sha256.Sum256([]byte(configDir))
	name := fmt.Sprintf("vp-%x.sock", sum[:8])
	tmpCandidate := filepath.Join(os.TempDir(), name)
	if len(tmpCandidate) <= 96 {
		return tmpCandidate
	}
	return filepath.Join("/tmp", name)
}

// WaitHandler accepts a LaunchRequest and returns whether it was accepted plus
// an optional completion channel used by `vp --wait` sessions. When the channel
// closes (target tab closed) or is nil (wait until window exit), the server
// sends "DONE\n" to the waiting client.
type WaitHandler func(LaunchRequest) (bool, <-chan struct{})

// Server listens for secondary VivaPad CLI launches on a Unix domain socket.
type Server struct {
	endpoint  string
	ln        net.Listener
	wg        sync.WaitGroup
	once      sync.Once
	closeCh   chan struct{}
	mu        sync.Mutex
	closing   bool
	waitConns map[net.Conn]struct{}
}

// TrySend attempts to deliver req to a running VivaPad instance at endpoint.
// It returns forwarded=false without error when no active listener is reachable.
func TrySend(endpoint string, req LaunchRequest) (bool, error) {
	return send(endpoint, req, false)
}

// TrySendWait delivers req and blocks until the main instance signals that the
// wait session completed (target tab closed or window exited). If the connection
// is closed by an exiting instance after acknowledgement, it is treated as done.
func TrySendWait(endpoint string, req LaunchRequest) (bool, error) {
	return send(endpoint, req, true)
}

func send(endpoint string, req LaunchRequest, wait bool) (bool, error) {
	if endpoint == "" {
		return false, nil
	}
	if _, err := os.Stat(endpoint); err != nil {
		return false, nil
	}
	conn, err := net.DialTimeout("unix", endpoint, 300*time.Millisecond)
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
	if len(payload)+1 > MaxPayloadBytes {
		return false, fmt.Errorf("singleinstance payload too large (%d bytes)", len(payload))
	}
	if _, err := conn.Write(append(payload, '\n')); err != nil {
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
	// Wait for the main instance to report completion. A closed connection also
	// means the instance exited, which satisfies the wait contract.
	_ = conn.SetDeadline(time.Time{})
	_, _ = reader.ReadString('\n')
	return true, nil
}

// Listen binds endpoint and forwards decoded LaunchRequest payloads to handle.
func Listen(endpoint string, handle func(LaunchRequest) bool) (*Server, error) {
	return ListenWait(endpoint, func(req LaunchRequest) (bool, <-chan struct{}) {
		if handle == nil {
			return true, nil
		}
		return handle(req), nil
	})
}

// ListenWait binds endpoint with wait-session support.
func ListenWait(endpoint string, handle WaitHandler) (*Server, error) {
	if endpoint == "" {
		return nil, errors.New("singleinstance: empty endpoint")
	}
	if err := os.MkdirAll(filepath.Dir(endpoint), 0700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(endpoint); err == nil {
		probe, dialErr := net.DialTimeout("unix", endpoint, 200*time.Millisecond)
		if dialErr == nil {
			_ = probe.Close()
			return nil, ErrAlreadyRunning
		}
		_ = os.Remove(endpoint)
	}
	ln, err := net.Listen("unix", endpoint)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(endpoint, 0600)

	srv := &Server{endpoint: endpoint, ln: ln, closeCh: make(chan struct{}), waitConns: make(map[net.Conn]struct{})}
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
	line, err := bufio.NewReader(io.LimitReader(conn, MaxPayloadBytes)).ReadBytes('\n')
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

// Close stops accepting connections, releases wait sessions, and removes the Unix socket file.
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
		_ = os.Remove(s.endpoint)
	})
	return closeErr
}
