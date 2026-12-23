package media

import (
	"net"
	"testing"
	"time"
)

// Browser media produces continuous RTP but no LAN RTCP. Audio activity must
// not suppress the relay's only carrier-facing RTCP liveness packets.
func TestRTCPKeepaliveContinuesDuringBrowserAudio(t *testing.T) {
	conn, peer := listenMediaUDP(t), listenMediaUDP(t)
	relay := newRTPRelay(nil, nil, conn, nil)
	relay.remoteAddrRTCP.Store(peer.LocalAddr().(*net.UDPAddr))
	relay.Monitor = NewRTPMonitor()
	relay.Monitor.UpdateLAN()
	relay.mu.Lock()
	relay.active = true
	relay.mu.Unlock()
	defer relay.Stop()
	relay.runRTCPKeepalive()
	if got := readUDP(t, peer); string(got) != string(emptyReceiverReport) {
		t.Fatalf("active audio RTCP = %x, want %x", got, emptyReceiverReport)
	}
}

func TestRTCPKeepaliveResumesAfterForwardedReportsStop(t *testing.T) {
	conn, peer := listenMediaUDP(t), listenMediaUDP(t)
	relay := newRTPRelay(nil, nil, conn, nil)
	relay.remoteAddrRTCP.Store(peer.LocalAddr().(*net.UDPAddr))
	relay.mu.Lock()
	relay.active = true
	relay.mu.Unlock()
	defer relay.Stop()
	relay.handleLANRTCPPacket(emptyReceiverReport, nil)
	if got := readUDP(t, peer); string(got) != string(emptyReceiverReport) {
		t.Fatal("forwarded report missing")
	}
	if relay.lastForwardedRTCP.Load() == 0 {
		t.Fatal("successful RTCP forwarding not tracked")
	}
	relay.runRTCPKeepalive()
	if err := peer.SetReadDeadline(time.Now().Add(rtcpSilenceProbeTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := peer.ReadFromUDP(make([]byte, 1500)); !isRTPRelayReadTimeout(err) {
		t.Fatalf("fresh RTCP should suppress duplicate: %v", err)
	}
	relay.lastForwardedRTCP.Store(time.Now().Add(-2 * rtcpKeepalive).UnixNano())
	relay.runRTCPKeepalive()
	if got := readUDP(t, peer); string(got) != string(emptyReceiverReport) {
		t.Fatal("fallback did not resume")
	}
}
