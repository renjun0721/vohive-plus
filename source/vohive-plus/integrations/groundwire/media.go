package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Media struct {
	pc                   *webrtc.PeerConnection
	track                *webrtc.TrackLocalStaticRTP
	udp                  *net.UDPConn
	id, lease, advertise string
	api                  *API
	mu                   sync.RWMutex
	remote               *net.UDPAddr
	dtmfPT               uint8
	dtmf                 func(string)
	once                 sync.Once
	fromPhone, toPhone   atomic.Uint64
	received, rejected   atomic.Uint64
	downTiming           rtpArrivalTiming
}

func newMedia(ctx context.Context, api *API, advertise string, low, high int) (*Media, error) {
	m, e := prepareMedia(ctx, api, advertise, low, high)
	if e != nil {
		return nil, e
	}
	if e = m.connect(ctx); e != nil {
		m.Close()
		return nil, e
	}
	return m, nil
}
func prepareMedia(ctx context.Context, api *API, advertise string, low, high int) (*Media, error) {
	m := &Media{api: api, advertise: advertise, dtmfPT: 255}
	var e error
	for p := low; p <= high; p++ {
		m.udp, e = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: p})
		if e == nil {
			break
		}
	}
	if m.udp == nil {
		return nil, errors.New("RTP port range exhausted")
	}
	engine := &webrtc.MediaEngine{}
	if e = engine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, PayloadType: 0}, webrtc.RTPCodecTypeAudio); e != nil {
		m.Close()
		return nil, e
	}
	settings := webrtc.SettingEngine{}
	// The backend API is on this router; gather only its local IPv4 paths.
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() || ip.Equal(net.ParseIP("192.168.100.1")) })
	m.pc, e = webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if e != nil {
		m.Close()
		return nil, e
	}
	m.pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		slog.Info("bridge WebRTC state", "state", state.String())
		if state == webrtc.PeerConnectionStateConnected {
			for _, sender := range m.pc.GetSenders() {
				if pair, err := sender.Transport().ICETransport().GetSelectedCandidatePair(); err == nil && pair != nil {
					slog.Info("bridge local audio path", "local", pair.Local.String(), "remote", pair.Remote.String())
				}
			}
		}
	})
	m.track, e = webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "voice", "groundwire")
	if e != nil {
		m.Close()
		return nil, e
	}
	sender, e := m.pc.AddTrack(m.track)
	if e != nil {
		m.Close()
		return nil, e
	}
	go func() {
		b := make([]byte, 1500)
		for {
			if _, _, e := sender.Read(b); e != nil {
				return
			}
		}
	}()
	m.pc.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			p, _, e := t.ReadRTP()
			if e != nil {
				return
			}
			m.downTiming.observe(time.Now(), p)
			m.mu.RLock()
			remote := m.remote
			m.mu.RUnlock()
			if remote == nil {
				continue
			}
			p.PayloadType = 0
			b, e := p.Marshal()
			if e == nil {
				if _, e = m.udp.WriteToUDP(b, remote); e == nil {
					m.toPhone.Add(1)
				}
			}
		}
	})
	offer, e := m.pc.CreateOffer(nil)
	if e != nil {
		m.Close()
		return nil, e
	}
	gather := webrtc.GatheringCompletePromise(m.pc)
	if e = m.pc.SetLocalDescription(offer); e != nil {
		m.Close()
		return nil, e
	}
	select {
	case <-gather:
	case <-ctx.Done():
		m.Close()
		return nil, ctx.Err()
	case <-time.After(8 * time.Second):
		m.Close()
		return nil, errors.New("WebRTC ICE gathering timeout")
	}
	return m, nil
}
func (m *Media) connect(ctx context.Context) error {
	var answer struct {
		MediaID string `json:"media_id"`
		Lease   string `json:"lease"`
		SDP     string `json:"sdp"`
	}
	if e := m.api.call(ctx, "POST", "/phone/media", "", map[string]string{"sdp": m.pc.LocalDescription().SDP}, &answer); e != nil {
		return e
	}
	m.mu.Lock()
	m.id, m.lease = answer.MediaID, answer.Lease
	m.mu.Unlock()
	if m.api.localMedia != "" {
		var err error
		answer.SDP, err = localBackendAnswer(answer.SDP, m.api.localMedia)
		if err != nil {
			return err
		}
	}
	if e := m.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.SDP}); e != nil {
		return e
	}
	go m.readRTP()
	return nil
}
func (m *Media) SDP() []byte {
	return []byte(fmt.Sprintf("v=0\r\no=vohive 1 1 IN IP4 %s\r\ns=VoHive\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-15\r\na=ptime:20\r\na=sendrecv\r\n", m.advertise, m.advertise, m.udp.LocalAddr().(*net.UDPAddr).Port))
}

// Only trusted private/Tailscale media is accepted in this first deployment.
// Public media and SRTP require a separately reviewed transport configuration.
func parseAudio(raw []byte, allowed func(net.IP) bool) (*net.UDPAddr, uint8, error) {
	var d sdp.SessionDescription
	if e := d.Unmarshal(raw); e != nil {
		return nil, 255, e
	}
	for _, md := range d.MediaDescriptions {
		if md.MediaName.Media != "audio" {
			continue
		}
		if strings.Join(md.MediaName.Protos, "/") != "RTP/AVP" {
			return nil, 255, errors.New("select RTP audio over the private network; SRTP is not enabled on this bridge")
		}
		conn := md.ConnectionInformation
		if conn == nil {
			conn = d.ConnectionInformation
		}
		if conn == nil || conn.Address == nil {
			return nil, 255, errors.New("missing audio address")
		}
		ip := net.ParseIP(conn.Address.Address)
		if ip == nil || ip.To4() == nil || !allowed(ip) {
			return nil, 255, errors.New("audio address outside allowed private networks")
		}
		if md.MediaName.Port.Value < 1024 || md.MediaName.Port.Value > 65535 {
			return nil, 255, errors.New("invalid audio port")
		}
		pcmu := false
		dtmf := uint8(255)
		for _, f := range md.MediaName.Formats {
			if f == "0" {
				pcmu = true
			}
		}
		for _, a := range md.Attributes {
			if a.Key == "rtpmap" {
				p := strings.Fields(a.Value)
				if len(p) == 2 && strings.EqualFold(p[1], "telephone-event/8000") {
					n, e := strconv.Atoi(p[0])
					if e == nil && n >= 96 && n <= 127 {
						dtmf = uint8(n)
					}
				}
			}
		}
		if !pcmu {
			return nil, 255, errors.New("Groundwire must enable PCMU (G.711 u-law)")
		}
		return &net.UDPAddr{IP: ip, Port: md.MediaName.Port.Value}, dtmf, nil
	}
	return nil, 255, errors.New("missing audio")
}
func (m *Media) SetRemote(raw []byte, allowed func(net.IP) bool) error {
	a, pt, e := parseAudio(raw, allowed)
	if e != nil {
		return e
	}
	m.mu.Lock()
	m.remote, m.dtmfPT = a, pt
	m.mu.Unlock()
	slog.Info("handset RTP destination", "address", a.String(), "local", m.udp.LocalAddr().String())
	return nil
}
func (m *Media) readRTP() {
	b := make([]byte, 2048)
	var last uint64
	for {
		n, src, e := m.udp.ReadFromUDP(b)
		if e != nil {
			return
		}
		m.received.Add(1)
		m.mu.RLock()
		remote, dtmf, fn := m.remote, m.dtmfPT, m.dtmf
		m.mu.RUnlock()
		if remote == nil || !src.IP.Equal(remote.IP) || src.Port != remote.Port {
			m.rejected.Add(1)
			continue
		}
		var p rtp.Packet
		if p.Unmarshal(b[:n]) != nil {
			continue
		}
		if p.PayloadType == dtmf && len(p.Payload) >= 4 && p.Payload[1]&0x80 != 0 {
			key := uint64(p.Timestamp)<<8 | uint64(p.Payload[0])
			if key != last && p.Payload[0] < 16 && fn != nil {
				last = key
				digits := "0123456789*#ABCD"
				digit := string(digits[p.Payload[0]])
				if p.Payload[0] < 12 {
					go fn(digit)
				}
			}
			continue
		}
		if p.PayloadType != 0 {
			continue
		}
		if e = m.track.WriteRTP(&p); e == nil {
			m.fromPhone.Add(1)
		}
	}
}
func (m *Media) Close() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		slog.Info("bridge RTP summary", "received", m.received.Load(), "rejected_source", m.rejected.Load(), "to_vohive", m.fromPhone.Load(), "to_handset", m.toPhone.Load())
		gap, lag := m.downTiming.snapshot()
		slog.Info("bridge downlink timing", "max_gap_ms", gap.Milliseconds(), "max_lag_growth_ms", lag.Milliseconds())
		if m.udp != nil {
			m.udp.Close()
		}
		if m.pc != nil {
			m.pc.Close()
		}
	})
}
func (m *Media) credentials() (string, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.id, m.lease
}
