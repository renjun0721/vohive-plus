package phone

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"github.com/gorilla/websocket"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/yibaiba/hideck/internal/callcaption"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCaptionsObserveBothDirectionsWithoutReplacingRTP(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"choices":[{"message":{"content":"fixture translation"}}]}`))
			return
		}
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		var start any
		if c.ReadJSON(&start) != nil {
			return
		}
		c.WriteJSON(map[string]any{"header": map[string]string{"event": "task-started"}})
		sent := false
		for {
			kind, b, e := c.ReadMessage()
			if e != nil {
				return
			}
			if sent || kind != websocket.BinaryMessage {
				continue
			}
			nonzero := false
			for i := 0; i+1 < len(b); i += 2 {
				if int16(binary.LittleEndian.Uint16(b[i:])) > 500 {
					nonzero = true
					break
				}
			}
			if !nonzero {
				continue
			}
			sent = true
			c.WriteJSON(map[string]any{"header": map[string]string{"event": "result-generated"}, "payload": map[string]any{"output": map[string]any{"sentence": map[string]any{"sentence_id": 1, "text": "fixture original", "sentence_end": false}}}})
		}
	}))
	defer provider.Close()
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
	cfg.Provider = "qwen"
	p := cfg.Profiles["qwen"]
	p.ASRKey = "fixture"
	p.TranslationKey = "fixture"
	p.ASREndpoint = "ws" + strings.TrimPrefix(provider.URL, "http")
	p.TranslationEndpoint = provider.URL
	cfg.Profiles["qwen"] = p
	if _, e = manager.captions.Update(callcaption.Update{Config: cfg}); e != nil {
		t.Fatal(e)
	}
	answer, e := manager.Create(context.Background(), "admin", completeLocalOffer(t, browser))
	if e != nil {
		t.Fatal(e)
	}
	if e = browser.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.SDP}); e != nil {
		t.Fatal(e)
	}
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
	readUDPRTP(t, ims)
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
		for {
			select {
			case <-tick.C:
				seq++
				p := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 12}, Payload: repeatByte(pcmToMuLaw(6000), 160)}
				track.WriteRTP(p)
				p.SSRC = 34
				p.Payload = repeatByte(pcmToMuLaw(10000), 160)
				raw, _ := p.Marshal()
				ims.WriteToUDP(raw, target.Address)
			case <-stop:
				return
			}
		}
	}()
	remote := waitRemoteTrack(t, remoteTracks)
	if p := readRemoteRTP(t, remote); p.Payload[80] != pcmToMuLaw(10000) {
		t.Fatal("captions replaced incoming audio")
	}
	deadline := time.Now().Add(3 * time.Second)
	seen := map[string]bool{}
	for time.Now().Before(deadline) {
		p := readUDPRTP(t, ims)
		if p.Payload[80] != pcmToMuLaw(6000) {
			t.Fatal("captions replaced outgoing audio")
		}
		for _, row := range manager.captionBroker.Snapshot().Rows {
			seen[row.Speaker] = true
		}
		if seen["me"] && seen["remote"] {
			break
		}
	}
	if !seen["me"] || !seen["remote"] {
		b, _ := json.Marshal(seen)
		t.Fatal("missing independent speaker", string(b))
	}
	cfg.Enabled = false
	manager.captions.Update(callcaption.Update{Config: cfg})
	session.configureCaptions()
	if len(manager.captionBroker.Snapshot().Streams) != 0 {
		t.Fatal("disabled stream remains")
	}
	if p := readRemoteRTP(t, remote); p.Payload[80] != pcmToMuLaw(10000) {
		t.Fatal("disabling captions interrupted original audio")
	}
}
