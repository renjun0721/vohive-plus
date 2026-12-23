package main

import (
	"context"
	"encoding/json"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLocalBackendAnswerRejectsNonLoopbackAndRemovesRelay(t *testing.T) {
	raw := "v=0\r\na=ice-ufrag:unchanged\r\na=candidate:relay 1 udp 1234 203.0.113.10 61580 typ host\r\na=candidate:other 1 tcp 123 203.0.113.11 9 typ host tcptype active\r\na=end-of-candidates\r\n"
	got, err := localBackendAnswer(raw, "127.0.0.1:61580")
	if err != nil || strings.Contains(got, "203.0.113.") || !strings.Contains(got, "127.0.0.1 61580 typ host") || !strings.Contains(got, "ice-ufrag:unchanged") {
		t.Fatalf("unexpected rewrite: %v %s", err, got)
	}
	for _, target := range []string{"203.0.113.1:61580", "192.168.100.1:61580", "127.0.0.1:0"} {
		if _, err := localBackendAnswer(raw, target); err == nil {
			t.Fatal("accepted non-loopback/invalid override", target)
		}
	}
}

func TestPublicAdvertisedBackendConnectsOverLoopbackWithAudio(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	mux := webrtc.NewICEUDPMux(nil, conn)
	defer mux.Close()
	settings := webrtc.SettingEngine{}
	settings.SetICEUDPMux(mux)
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	settings.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	backendAPI := webrtc.NewAPI(webrtc.WithSettingEngine(settings))
	pc, err := backendAPI.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "echo", "local-backend")
	if err != nil {
		t.Fatal(err)
	}
	sender, err := pc.AddTrack(track)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		data := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(data); err != nil {
				return
			}
		}
	}()
	pc.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			p, _, err := remote.ReadRTP()
			if err != nil {
				return
			}
			if track.WriteRTP(p) != nil {
				return
			}
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SDP string `json:"sdp"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "body", 400)
			return
		}
		if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: body.SDP}) != nil {
			http.Error(w, "offer", 400)
			return
		}
		gather := webrtc.GatheringCompletePromise(pc)
		answer, err := pc.CreateAnswer(nil)
		if err != nil || pc.SetLocalDescription(answer) != nil {
			http.Error(w, "answer", 500)
			return
		}
		<-gather
		lines := strings.Split(pc.LocalDescription().SDP, "\r\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "a=candidate:") {
				fields := strings.Fields(line)
				fields[4] = "203.0.113.10"
				lines[i] = strings.Join(fields, " ")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"media_id": "fixture-local", "lease": "fixture-only", "sdp": strings.Join(lines, "\r\n")})
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(conn.LocalAddr().String())
	api := &API{base: server.URL, secret: "fixture", client: server.Client(), localMedia: net.JoinHostPort("127.0.0.1", port)}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	m, err := newMedia(ctx, api, "127.0.0.1", 63100, 63131)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	phone, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	m.mu.Lock()
	m.remote = phone.LocalAddr().(*net.UDPAddr)
	m.mu.Unlock()
	deadline := time.Now().Add(4 * time.Second)
	for m.pc.ConnectionState() != webrtc.PeerConnectionStateConnected && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	pair, err := m.pc.GetSenders()[0].Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Remote.Address != "127.0.0.1" || int(pair.Remote.Port) != intMust(port) {
		t.Fatalf("not loopback: %v %v", pair, err)
	}
	packet := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: 1, Timestamp: 160, SSRC: 9}, Payload: make([]byte, 160)}
	if err = m.track.WriteRTP(packet); err != nil {
		t.Fatal(err)
	}
	_ = phone.SetReadDeadline(time.Now().Add(2 * time.Second))
	data := make([]byte, 2048)
	n, _, err := phone.ReadFromUDP(data)
	if err != nil {
		t.Fatal("no bidirectional audio", err)
	}
	var result rtp.Packet
	if result.Unmarshal(data[:n]) != nil || len(result.Payload) != 160 {
		t.Fatal("invalid echoed audio")
	}
}
func intMust(s string) int { n, _ := strconv.Atoi(s); return n }
