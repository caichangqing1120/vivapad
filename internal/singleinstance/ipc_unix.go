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

// Server listens for secondary VivaPad CLI launches on a Unix domain socket.
type Server struct {
	endpoint string
	ln       net.Listener
	wg       sync.WaitGroup
	once     sync.Once
}

// TrySend attempts to deliver req to a running VivaPad instance at endpoint.
// It returns forwarded=false without error when no active listener is reachable.
func TrySend(endpoint string, req LaunchRequest) (bool, error) {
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
	ack, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(ack) != "OK" {
		return false, nil
	}
	return true, nil
}

// Listen binds endpoint and forwards decoded LaunchRequest payloads to handle.
func Listen(endpoint string, handle func(LaunchRequest) bool) (*Server, error) {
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

	srv := &Server{endpoint: endpoint, ln: ln}
	srv.wg.Add(1)
	go srv.serve(handle)
	return srv, nil
}

func (s *Server) serve(handle func(LaunchRequest) bool) {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn, handle)
	}
}

func (s *Server) handleConn(conn net.Conn, handle func(LaunchRequest) bool) {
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
	// Acknowledge only after the window has accepted the request.
	if handle != nil && !handle(req) {
		return
	}
	_, _ = conn.Write([]byte("OK\n"))
}

// Close stops accepting connections and removes the Unix socket file.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	s.once.Do(func() {
		closeErr = s.ln.Close()
		s.wg.Wait()
		_ = os.Remove(s.endpoint)
	})
	return closeErr
}
