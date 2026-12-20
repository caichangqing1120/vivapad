package globalhotkey

import (
	"encoding/binary"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestX11WireProtocolGrabTriggerAndUngrab(t *testing.T) {
	network, addr, num, err := parseX11Display(":0.0")
	if err != nil || network != "unix" || addr != "/tmp/.X11-unix/X0" || num != 0 {
		t.Fatalf("parseX11Display(:0.0) = %q %q %d %v", network, addr, num, err)
	}

	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()

	var triggered atomic.Int32
	ungrabCount := make(chan int, 1)

	go func() {
		var req [12]byte
		if _, err := io.ReadFull(serverConn, req[:]); err != nil {
			return
		}
		setupBody := make([]byte, 40)
		setupBody[20] = 1
		setupBody[21] = 0
		setupBody[26] = 8
		setupBody[27] = 16
		binary.LittleEndian.PutUint32(setupBody[32:36], 0x000001a4)
		var setupHdr [8]byte
		setupHdr[0] = 1
		binary.LittleEndian.PutUint16(setupHdr[6:8], uint16(len(setupBody)/4))
		_, _ = serverConn.Write(setupHdr[:])
		_, _ = serverConn.Write(setupBody)

		var km [8]byte
		if _, err := io.ReadFull(serverConn, km[:]); err != nil {
			return
		}
		count := int(km[5])
		syms := make([]byte, count*4)
		binary.LittleEndian.PutUint32(syms[(12-8)*4:(12-8)*4+4], 0x0020)
		var rep [32]byte
		rep[0] = 1
		rep[1] = 1
		binary.LittleEndian.PutUint32(rep[4:8], uint32(len(syms)/4))
		_, _ = serverConn.Write(rep[:])
		_, _ = serverConn.Write(syms)

		grabBuf := make([]byte, 4*16)
		if _, err := io.ReadFull(serverConn, grabBuf); err != nil {
			return
		}

		var ev [32]byte
		ev[0] = x11EventKeyPress
		ev[1] = 12
		_, _ = serverConn.Write(ev[:])

		ungrabs := 0
		var u [12]byte
		for range 4 {
			if _, err := io.ReadFull(serverConn, u[:]); err != nil {
				break
			}
			if u[0] == x11OpUngrabKey && u[1] == 12 {
				ungrabs++
			}
		}
		ungrabCount <- ungrabs
	}()

	spec, err := Parse(DefaultShortcut)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := x11ConnectAndGrab(clientConn, spec, "", nil, func() {
		triggered.Add(1)
	})
	if err != nil {
		t.Fatalf("x11ConnectAndGrab: %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for triggered.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if triggered.Load() != 1 {
		t.Fatalf("expected 1 X11 hotkey trigger, got %d", triggered.Load())
	}

	if err := handle.Close(); err != nil {
		t.Fatalf("handle.Close: %v", err)
	}
	select {
	case n := <-ungrabCount:
		if n != 4 {
			t.Fatalf("expected 4 UngrabKey packets, got %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for X11 UngrabKey packets")
	}

}
