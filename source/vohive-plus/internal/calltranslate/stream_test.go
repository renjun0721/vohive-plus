package calltranslate

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func await(t *testing.T, predicate func() bool) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		if predicate() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}
func TestStreamProtocolAudioAndClose(t *testing.T) {
	var inputs, closed atomic.Int32
	var valid atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		valid.Store(r.URL.Query().Get("model") == "fixture" && r.Header.Get("Authorization") == "Bearer fixture-key")
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		defer closed.Add(1)
		var update map[string]any
		if conn.ReadJSON(&update) != nil {
			return
		}
		session, _ := update["session"].(map[string]any)
		audio, _ := session["audio"].(map[string]any)
		output, _ := audio["output"].(map[string]any)
		if output["language"] != "zh" {
			valid.Store(false)
		}
		conn.WriteJSON(map[string]string{"type": "session.updated"})
		for {
			var event struct {
				Type  string
				Audio string
			}
			if conn.ReadJSON(&event) != nil {
				return
			}
			raw, e := base64.StdEncoding.DecodeString(event.Audio)
			if e != nil || event.Type != "session.input_audio_buffer.append" || len(raw) != 4800 {
				valid.Store(false)
				return
			}
			inputs.Add(1)
			pcm := make([]byte, 4800)
			for i := 0; i < len(pcm); i += 2 {
				binary.LittleEndian.PutUint16(pcm[i:], uint16(2400))
			}
			conn.WriteJSON(map[string]string{"type": "session.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(pcm)})
		}
	}))
	defer server.Close()
	cfg := Defaults()
	cfg.Endpoint = "ws" + strings.TrimPrefix(server.URL, "http")
	cfg.Model = "fixture"
	cfg.APIKey = "fixture-key"
	s := NewStream(context.Background(), cfg, "zh")
	defer s.Close()
	await(t, func() bool { return s.Status().State == "translating" })
	for i := 0; i < 5; i++ {
		s.Push(make([]int16, 160))
	}
	await(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.output) >= 800 })
	got := s.Take(160)
	if got[80] < 2390 || got[80] > 2410 {
		t.Fatal("bad PCM", got[80])
	}
	if !valid.Load() || inputs.Load() != 1 {
		t.Fatal("wire protocol mismatch")
	}
	s.Close()
	await(t, func() bool { return closed.Load() == 1 })
	for _, v := range s.Take(160) {
		if v != 0 {
			t.Fatal("queued audio survived close")
		}
	}
	for i := 0; i < 1000; i++ {
		s.Push(make([]int16, 160))
	}
	if s.Status().State != "off" {
		t.Fatal("closed stream reactivated")
	}
}
func TestStreamErrorDoesNotLeakProviderMessageOrCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		var update any
		c.ReadJSON(&update)
		c.WriteJSON(map[string]any{"type": "error", "error": map[string]string{"message": "echoed-fixture-secret", "code": "bad"}})
	}))
	defer server.Close()
	cfg := Defaults()
	cfg.Endpoint = "ws" + strings.TrimPrefix(server.URL, "http")
	s := NewStream(context.Background(), cfg, "en")
	defer s.Close()
	await(t, func() bool { return s.Status().State == "error" })
	raw, _ := json.Marshal(s.Status())
	if strings.Contains(string(raw), "echoed-fixture-secret") {
		t.Fatal("upstream detail leaked")
	}
}
func TestStreamingResamplerPreservesChunkBoundariesAndFiltersAliasing(t *testing.T) {
	raw := make([]byte, 4800)
	for i := 0; i < len(raw); i += 2 {
		binary.LittleEndian.PutUint16(raw[i:], uint16(i*3))
	}
	var whole, parts downsampler
	a := whole.convert(raw)
	var b []int16
	for i := 0; i < len(raw); {
		end := min(i+37, len(raw))
		b = append(b, parts.convert(raw[i:end])...)
		i = end
	}
	if len(a) != 800 || len(a) != len(b) {
		t.Fatal("sample count drift", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatal("chunk-dependent sample", i)
		}
	}
	// 12 kHz alternating energy must not alias strongly into 8 kHz speech.
	for i := 0; i < len(raw); i += 2 {
		v := int16(16000)
		if i%4 == 0 {
			v = -v
		}
		binary.LittleEndian.PutUint16(raw[i:], uint16(v))
	}
	var antiAlias downsampler
	filtered := antiAlias.convert(raw)
	for _, v := range filtered[30:] {
		if v > 100 || v < -100 {
			t.Fatal("alias energy", v)
		}
	}
	var up upsampler
	if got := len(up.convert(make([]int16, 160))); got != 960 {
		t.Fatal("wrong 24 kHz size", got)
	}
}

func TestLocalAdapterDoesNotReceiveStoredCloudKey(t *testing.T) {
	seen := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization")
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var event map[string]any
			if conn.ReadJSON(&event) != nil {
				return
			}
			conn.WriteJSON(map[string]string{"type": "session.updated"})
		}
	}))
	defer server.Close()
	cfg := Defaults()
	cfg.Endpoint = "ws" + strings.TrimPrefix(server.URL, "http")
	cfg.Model = LocalModel
	cfg.APIKey = "stored-cloud-fixture-key"
	s := NewStream(context.Background(), cfg, "zh")
	defer s.Close()
	select {
	case auth := <-seen:
		if auth != "" {
			t.Fatal("cloud key sent to local model")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no local connection")
	}
	await(t, func() bool { return s.Status().State == "translating" })
}
