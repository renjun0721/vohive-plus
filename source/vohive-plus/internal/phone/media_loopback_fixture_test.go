package phone

import (
	"github.com/pion/webrtc/v4"
	"net"
)

// These tests exercise two peers in the same process. Use real loopback UDP,
// ICE and DTLS, independently of router uplinks, Tailscale and transparent
// proxy routing. All audio, receive-only, timing and recording assertions stay.
func loopbackMediaTestSettings() webrtc.SettingEngine {
	s := webrtc.SettingEngine{}
	s.SetIncludeLoopbackCandidate(true)
	s.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	s.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	return s
}
func newLoopbackMediaTestManager(options MediaOptions) (*MediaManager, error) {
	options.UDPAddress = "127.0.0.1:0"
	m, err := NewMediaManager(options)
	if err != nil {
		return nil, err
	}
	engine := &webrtc.MediaEngine{}
	err = engine.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, PayloadType: 0,
	}, webrtc.RTPCodecTypeAudio)
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	settings := loopbackMediaTestSettings()
	settings.SetICEUDPMux(m.mux)
	m.api = webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithSettingEngine(settings))
	return m, nil
}
