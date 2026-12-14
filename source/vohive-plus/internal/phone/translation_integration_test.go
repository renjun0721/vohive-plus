package phone

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/yibaiba/hideck/internal/calltranslate"
)

func TestAITranslationRoutesRealRTPIndependentlyAndRestoresOriginal(t *testing.T) {
	for _, directions := range []struct {
		name               string
		incoming, outgoing bool
	}{{"both", true, true}, {"listen", true, false}, {"speak", false, true}} {
		t.Run(directions.name, func(t *testing.T) {
			var zh, en, closed atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if e != nil {
					return
				}
				defer c.Close()
				defer closed.Add(1)
				var update struct {
					Session struct {
						Audio struct{ Output struct{ Language string } }
					}
				}
				if c.ReadJSON(&update) != nil {
					return
				}
				language := update.Session.Audio.Output.Language
				value := int16(1600)
				if language == "zh" {
					zh.Add(1)
				} else if language == "en" {
					en.Add(1)
					value = -2400
				} else {
					return
				}
				c.WriteJSON(map[string]string{"type": "session.updated"})
				for {
					var event struct {
						Type  string
						Audio string
					}
					if c.ReadJSON(&event) != nil {
						return
					}
					if event.Type != "session.input_audio_buffer.append" {
						return
					}
					pcm := make([]byte, 4800)
					for i := 0; i < len(pcm); i += 2 {
						binary.LittleEndian.PutUint16(pcm[i:], uint16(value))
					}
					if c.WriteJSON(map[string]string{"type": "session.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(pcm)}) != nil {
						return
					}
				}
			}))
			defer provider.Close()
			browser, track, remoteTracks := newTranslationBrowserPeer(t)
			defer browser.Close()
			manager, err := newTranslationTestManager(MediaOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			cfg := calltranslate.Defaults()
			cfg.Enabled = true
			cfg.Incoming = directions.incoming
			cfg.Outgoing = directions.outgoing
			cfg.Endpoint = "ws" + strings.TrimPrefix(provider.URL, "http")
			cfg.Model = "fixture"
			if _, err = manager.translation.Update(calltranslate.Update{Config: cfg}); err != nil {
				t.Fatal(err)
			}
			answer, err := manager.Create(context.Background(), "admin", completeLocalOffer(t, browser))
			if err != nil {
				t.Fatal(err)
			}
			if err = browser.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.SDP}); err != nil {
				t.Fatal(err)
			}
			waitPeerConnected(t, browser)
			ims, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer ims.Close()
			session := manager.Get(answer.MediaID)
			if err = session.Attach(g711EndpointSDP(ims.LocalAddr().(*net.UDPAddr).Port, "PCMU", 0)); err != nil {
				t.Fatal(err)
			}
			readUDPRTP(t, ims)
			target, err := parseRTPEndpoint(session.PlainSDP())
			if err != nil {
				t.Fatal(err)
			}
			stop := make(chan struct{})
			defer close(stop)
			go func() {
				ticker := time.NewTicker(20 * time.Millisecond)
				defer ticker.Stop()
				var seq uint16
				for {
					select {
					case <-ticker.C:
						seq++
						p := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 12}, Payload: repeatByte(pcmToMuLaw(6000), 160)}
						track.WriteRTP(p)
						p.Header.SSRC = 34
						p.Payload = repeatByte(pcmToMuLaw(10000), 160)
						raw, _ := p.Marshal()
						ims.WriteToUDP(raw, target.Address)
					case <-stop:
						return
					}
				}
			}()
			remote := waitRemoteTrack(t, remoteTracks)
			downWant := pcmToMuLaw(10000)
			if directions.incoming {
				downWant = pcmToMuLaw(1600)
			}
			upWant := pcmToMuLaw(6000)
			if directions.outgoing {
				upWant = pcmToMuLaw(-2400)
			}
			assertAudio := func(read func() *rtp.Packet, want, forbidden byte) {
				t.Helper()
				end := time.Now().Add(3 * time.Second)
				for time.Now().Before(end) {
					p := read()
					if len(p.Payload) != 160 {
						t.Fatal("bad packet duration")
					}
					sample := p.Payload[80]
					if sample == forbidden && want != forbidden {
						t.Fatal("original audio leaked into enabled translation direction")
					}
					if sample == want {
						return
					}
				}
				t.Fatal("translated audio did not arrive")
			}
			assertAudio(func() *rtp.Packet { return readRemoteRTP(t, remote) }, downWant, pcmToMuLaw(10000))
			assertAudio(func() *rtp.Packet { return readUDPRTP(t, ims) }, upWant, pcmToMuLaw(6000))
			if directions.incoming != (zh.Load() == 1) || directions.outgoing != (en.Load() == 1) {
				t.Fatal("wrong model language streams", zh.Load(), en.Load())
			}
			cfg.Enabled = false
			if _, err = manager.translation.Update(calltranslate.Update{Config: cfg}); err != nil {
				t.Fatal(err)
			}
			session.configureTranslation(cfg)
			// Discard packets already in the receiver before off; then require original audio.
			awaitOriginal := func(read func() *rtp.Packet, want byte) {
				t.Helper()
				end := time.Now().Add(3 * time.Second)
				for time.Now().Before(end) {
					if read().Payload[80] == want {
						return
					}
				}
				t.Fatal("original audio was not restored")
			}
			awaitOriginal(func() *rtp.Packet { return readRemoteRTP(t, remote) }, pcmToMuLaw(10000))
			awaitOriginal(func() *rtp.Packet { return readUDPRTP(t, ims) }, pcmToMuLaw(6000))
			wantClosed := int32(0)
			if directions.incoming {
				wantClosed++
			}
			if directions.outgoing {
				wantClosed++
			}
			end := time.Now().Add(time.Second)
			for closed.Load() != wantClosed && time.Now().Before(end) {
				time.Sleep(time.Millisecond)
			}
			if closed.Load() != wantClosed {
				t.Fatal("cloud connection survived off")
			}
		})
	}
}
