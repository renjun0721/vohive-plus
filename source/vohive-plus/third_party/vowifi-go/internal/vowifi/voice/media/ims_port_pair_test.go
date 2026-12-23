package media

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type exactPortListener struct{ requested []int }

func (l *exactPortListener) ListenPacket(_ context.Context, _ string, address net.Addr) (net.PacketConn, error) {
	addr := address.(*net.UDPAddr)
	l.requested = append(l.requested, addr.Port)
	return net.ListenUDP(udpNetwork(addr.IP), addr)
}

func TestIMSRTCPReceivesAtAdvertisedRTPPlusOne(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1"} {
		t.Run(ip, func(t *testing.T) {
			l := &exactPortListener{}
			relay, err := NewRTPRelayWithListener(l, ip, "127.0.0.1", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer relay.Stop()
			rtp := packetConnUDPAddr(relay.connIMS)
			rtcp := packetConnUDPAddr(relay.connIMSRTCP)
			if rtcp.Port != rtp.Port+1 {
				t.Fatalf("advertised RTCP %d != actual listener %d", rtp.Port+1, rtcp.Port)
			}
			sender, err := net.ListenUDP(udpNetwork(rtp.IP), &net.UDPAddr{IP: rtp.IP})
			if err != nil {
				t.Fatal(err)
			}
			defer sender.Close()
			target := &net.UDPAddr{IP: rtp.IP, Port: rtp.Port + 1}
			if _, err := sender.WriteToUDP(emptyReceiverReport, target); err != nil {
				t.Fatal(err)
			}
			if got := readUDPFromPacketConn(t, relay.connIMSRTCP); string(got) != string(emptyReceiverReport) {
				t.Fatal("advertised port does not receive RTCP")
			}
		})
	}
}

func readUDPFromPacketConn(t *testing.T, conn net.PacketConn) []byte {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 1500)
	n, _, err := conn.ReadFrom(data)
	if err != nil {
		t.Fatal(err)
	}
	return data[:n]
}

// A failed adjacent bind must release the first RTP socket. Retry is bounded
// so a permanent listener failure cannot leak sockets or loop indefinitely.
type failingRTCPListener struct {
	failures     int
	rtp          []net.PacketConn
	rtcpAttempts int
}

func (l *failingRTCPListener) ListenPacket(_ context.Context, _ string, address net.Addr) (net.PacketConn, error) {
	addr := address.(*net.UDPAddr)
	if addr.Port != 0 {
		l.rtcpAttempts++
		if l.rtcpAttempts <= l.failures {
			return nil, errors.New("simulated RTCP collision")
		}
	}
	conn, err := net.ListenUDP(udpNetwork(addr.IP), addr)
	if err == nil && addr.Port == 0 {
		l.rtp = append(l.rtp, conn)
	}
	return conn, err
}
func assertPacketConnClosed(t *testing.T, conn net.PacketConn) {
	t.Helper()
	_, err := conn.WriteTo([]byte{1}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9})
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("failed bind left RTP socket open: %v", err)
	}
}
func TestIMSPortPairRetriesAndClosesFailedRTP(t *testing.T) {
	l := &failingRTCPListener{failures: 1}
	rtp, rtcp, err := listenIMSRTPPair(l, net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	defer rtp.Close()
	defer rtcp.Close()
	if len(l.rtp) < 2 {
		t.Fatal("RTCP failure did not retry")
	}
	assertPacketConnClosed(t, l.rtp[0])
	if packetConnUDPAddr(rtcp).Port != packetConnUDPAddr(rtp).Port+1 {
		t.Fatal("retry returned mismatched pair")
	}
}
func TestIMSPortPairExhaustionClosesAllRTP(t *testing.T) {
	l := &failingRTCPListener{failures: 1000}
	rtp, rtcp, err := listenIMSRTPPair(l, net.IPv4(127, 0, 0, 1))
	if err == nil || rtp != nil || rtcp != nil {
		t.Fatal("permanent RTCP bind failure must fail closed")
	}
	if len(l.rtp) != 32 || l.rtcpAttempts != 32 {
		t.Fatalf("unbounded or incomplete retry: %d/%d", len(l.rtp), l.rtcpAttempts)
	}
	for _, conn := range l.rtp {
		assertPacketConnClosed(t, conn)
	}
}
