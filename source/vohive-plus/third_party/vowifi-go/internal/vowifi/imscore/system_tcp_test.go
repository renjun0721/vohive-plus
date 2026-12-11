//go:build linux

package imscore

import (
	"context"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestSystemIMSListenerUsesPlainTCPWithMPTCPDefault(t *testing.T) {
	t.Setenv("GODEBUG", "multipathtcp=1")
	listener, err := (&SystemIMSNetwork{}).ListenTCP(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	raw, err := listener.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var protocol int
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		protocol, socketErr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_PROTOCOL)
	}); err != nil {
		t.Fatal(err)
	}
	if socketErr != nil {
		t.Fatal(socketErr)
	}
	if protocol != syscall.IPPROTO_TCP {
		t.Fatalf("IMS socket protocol=%d, want plain TCP", protocol)
	}
}

func TestSystemIMSDialersUsePlainTCPWithMPTCPDefault(t *testing.T) {
	t.Setenv("GODEBUG", "multipathtcp=1")
	n := &SystemIMSNetwork{}
	listener, err := n.ListenTCP(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	for _, explicitLocal := range []bool{false, true} {
		var conn net.Conn
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if explicitLocal {
			conn, err = n.DialTCPContext(ctx, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}, listener.Addr().(*net.TCPAddr))
		} else {
			conn, err = n.DialContext(ctx, "tcp", listener.Addr().String())
		}
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := conn.(syscall.Conn).SyscallConn()
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		var protocol int
		var socketErr error
		err = raw.Control(func(fd uintptr) {
			protocol, socketErr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_PROTOCOL)
		})
		conn.Close()
		if err != nil || socketErr != nil || protocol != syscall.IPPROTO_TCP {
			t.Fatalf("explicitLocal=%v protocol=%d errors=%v/%v", explicitLocal, protocol, err, socketErr)
		}
	}
}
