package phone

import (
	"context"
	"encoding/binary"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/yibaiba/hideck/internal/callcaption"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Explicit opt-in: a prepared localhost model service and synthetic fixtures.
func TestCaptionsWithActualLocalModelsAndTelephoneRTP(t *testing.T) {
	fixtures := os.Getenv("VOHIVE_CAPTION_SYNTHETIC_FIXTURES")
	if fixtures == "" {
		t.Skip("requires prepared local models and fixed synthetic WAV fixtures")
	}
	load := func(name string) []byte {
		t.Helper()
		raw, e := os.ReadFile(filepath.Join(fixtures, name))
		if e != nil {
			t.Fatal(e)
		}
		valid := false
		for at := 12; at+8 <= len(raw); {
			n := int(binary.LittleEndian.Uint32(raw[at+4:]))
			if at+8+n > len(raw) {
				t.Fatal("truncated fixture")
			}
			chunk := raw[at+8 : at+8+n]
			if string(raw[at:at+4]) == "fmt " {
				valid = n >= 16 && binary.LittleEndian.Uint16(chunk) == 1 && binary.LittleEndian.Uint16(chunk[2:]) == 1 && binary.LittleEndian.Uint32(chunk[4:]) == 8000 && binary.LittleEndian.Uint16(chunk[14:]) == 16
			}
			if string(raw[at:at+4]) == "data" {
				if !valid {
					t.Fatal("fixture is not 8kHz mono PCM16")
				}
				out := make([]byte, n/2)
				for i := range out {
					out[i] = pcmToMuLaw(int16(binary.LittleEndian.Uint16(chunk[i*2:])))
				}
				return out
			}
			at += 8 + n + n%2
		}
		t.Fatal("missing fixture audio")
		return nil
	}
	remoteAudio := load("input-0-en.wav")
	myAudio := load("input-6-zh.wav")
	browser, track, remoteTracks := newTranslationBrowserPeer(t)
	defer browser.Close()
	manager, e := newTranslationTestManager(MediaOptions{})
	if e != nil {
		t.Fatal(e)
	}
	defer manager.Close()
	defer manager.captionBroker.Clear()
	cfg := manager.captions.Snapshot()
	cfg.Enabled = true
	if _, e = manager.captions.Update(callcaption.Update{Config: cfg}); e != nil {
		t.Fatal(e)
	}
	answer, e := manager.Create(context.Background(), "admin", completeLocalOffer(t, browser))
	if e != nil {
		t.Fatal(e)
	}
	browser.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.SDP})
	waitPeerConnected(t, browser)
	ims, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer ims.Close()
	session := manager.Get(answer.MediaID)
	if e = session.Attach(g711EndpointSDP(ims.LocalAddr().(*net.UDPAddr).Port, "PCMU", 0)); e != nil {
		t.Fatal(e)
	}
	target, e := parseRTPEndpoint(session.PlainSDP())
	if e != nil {
		t.Fatal(e)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		var seq uint16
		offset := 0
		for {
			select {
			case <-tick.C:
				seq++
				payload := func(audio []byte) []byte {
					p := repeatByte(0xff, 160)
					if offset < len(audio) {
						copy(p, audio[offset:])
					}
					return p
				}
				p := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 10}, Payload: payload(myAudio)}
				track.WriteRTP(p)
				p.SSRC = 20
				p.Payload = payload(remoteAudio)
				raw, _ := p.Marshal()
				ims.WriteToUDP(raw, target.Address)
				offset += 160
			case <-stop:
				return
			}
		}
	}()
	// Drain the actual remote track; the observer must not need a separate media lease.
	remote := waitRemoteTrack(t, remoteTracks)
	go func() {
		for {
			if _, _, e := remote.ReadRTP(); e != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		snap := manager.captionBroker.Snapshot()
		seen := map[string]bool{}
		for _, row := range snap.Rows {
			if row.Final && row.Translation != "" {
				if row.Speaker == "remote" && strings.Contains(strings.ToLower(row.Text), "hello") {
					seen["remote"] = true
				}
				if row.Speaker == "me" && strings.Contains(row.Text, "取消") {
					seen["me"] = true
				}
			}
		}
		if seen["remote"] && seen["me"] {
			t.Log("PASS: actual local models generated both bilingual speakers from original telephone RTP")
			return
		}
		for _, state := range snap.Streams {
			if state.State == "error" {
				t.Fatal("local caption stream failed")
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("actual RTP captions did not produce both final translations")
}
