package phone

import (
	"github.com/pion/webrtc/v4"
	"net"
	"testing"
)

// These tests exercise two peers in the same process. Use real loopback UDP,
// ICE and DTLS, independently of router uplinks, Tailscale and transparent
// proxy routing. All audio, receive-only, timing and recording assertions stay.
func translationTestSettings() webrtc.SettingEngine {
	s := webrtc.SettingEngine{}
	s.SetIncludeLoopbackCandidate(true)
	s.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	s.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	return s
}
func newTranslationTestManager(options MediaOptions) (*MediaManager, error) {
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
	settings := translationTestSettings()
	settings.SetICEUDPMux(m.mux)
	m.api = webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithSettingEngine(settings))
	return m, nil
}

func newTranslationBrowserPeer(t *testing.T) (*webrtc.PeerConnection, *webrtc.TrackLocalStaticRTP, <-chan *webrtc.TrackRemote) {
	t.Helper()
	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1},
		PayloadType:        0,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	peer, err := webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithSettingEngine(translationTestSettings())).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1,
	}, "microphone", "browser")
	if err != nil {
		t.Fatal(err)
	}
	sender, err := peer.AddTrack(track)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buffer := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(buffer); err != nil {
				return
			}
		}
	}()
	remoteTracks := make(chan *webrtc.TrackRemote, 1)
	peer.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { remoteTracks <- remote })
	return peer, track, remoteTracks
}
