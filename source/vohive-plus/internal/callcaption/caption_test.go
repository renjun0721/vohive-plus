package callcaption

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoubaoConnectionAuthAndAudioFrames(t *testing.T) {
	verified := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"}}]}`)
			return
		}
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		kind, raw, e := c.ReadMessage()
		if e != nil || kind != websocket.BinaryMessage || len(raw) < 12 {
			return
		}
		z, e := gzip.NewReader(bytes.NewReader(raw[12:]))
		if e != nil {
			return
		}
		payload, e := io.ReadAll(z)
		z.Close()
		if e != nil {
			return
		}
		var init struct {
			Audio   struct{ Rate int }
			Request struct {
				ModelName string `json:"model_name"`
			}
		}
		json.Unmarshal(payload, &init)
		auth := r.Header.Get("X-Api-Key") == "asr-fixture" && r.Header.Get("X-Api-App-Key") == "" && r.Header.Get("X-Api-Resource-Id") == "fixture-resource" && init.Audio.Rate == 16000 && init.Request.ModelName == "bigmodel" && raw[1]>>4 == 1
		c.WriteMessage(websocket.BinaryMessage, doubaoPacket(9, 1, 1, []byte(`{"result":{}}`)))
		kind, raw, e = c.ReadMessage()
		if e != nil || kind != websocket.BinaryMessage || len(raw) < 12 {
			return
		}
		z, e = gzip.NewReader(bytes.NewReader(raw[12:]))
		if e != nil {
			return
		}
		pcm, _ := io.ReadAll(z)
		z.Close()
		verified <- auth && raw[1]>>4 == 2 && len(pcm) == 3200
		c.WriteMessage(websocket.BinaryMessage, doubaoPacket(9, 2, 1, []byte(`{"result":{"utterances":[{"text":"Hello","start_time":1,"definite":true}]}}`)))
		for {
			if _, _, e = c.ReadMessage(); e != nil {
				return
			}
		}
	}))
	defer server.Close()
	cfg := Defaults()
	cfg.Provider = "doubao"
	p := cfg.Profiles["doubao"]
	p.ASREndpoint = "ws" + strings.TrimPrefix(server.URL, "http")
	p.TranslationEndpoint = server.URL
	p.ASRKey = "asr-fixture"
	p.TranslationKey = "mt-fixture"
	p.ResourceID = "fixture-resource"
	cfg.Profiles["doubao"] = p
	b := NewBroker()
	defer b.Clear()
	s := NewStream(cfg, b, "media", "me")
	defer s.Close()
	s.Push(make([]int16, 800))
	select {
	case ok := <-verified:
		if !ok {
			t.Fatal("bad auth, metadata or PCM framing")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no binary audio frame")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows := b.Snapshot().Rows
		if len(rows) == 1 && rows[0].Translation == "你好" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("Doubao caption not translated")
}

func TestSettingsKeepKeysPrivateAndSeparate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	m := NewManager(path)
	c := m.Snapshot()
	p := c.Profiles["qwen"]
	p.ASRKey = "asr-fixture-secret"
	p.TranslationKey = "mt-fixture-secret"
	c.Profiles["qwen"] = p
	v, e := m.Update(Update{Config: c})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(v)
	if bytes.Contains(raw, []byte("fixture-secret")) {
		t.Fatal("secret returned")
	}
	if !v.Profiles["qwen"].ASRKeyConfigured {
		t.Fatal("missing key flag")
	}
	v.Provider = "local"
	if _, e = m.Update(Update{Config: v.Config}); e != nil {
		t.Fatal(e)
	}
	if m.Snapshot().Profiles["qwen"].ASRKey != p.ASRKey {
		t.Fatal("retained cloud key lost")
	}
	stat, _ := os.Stat(path)
	if stat.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	if NewManager(path).Snapshot().Profiles["qwen"].TranslationKey != p.TranslationKey {
		t.Fatal("credentials not persisted")
	}
	c = m.View().Config
	c.Provider = "doubao"
	c.Enabled = true
	if _, e = m.Update(Update{Config: c}); e == nil {
		t.Fatal("enabled unconfigured service")
	}
	os.WriteFile(path, []byte("invalid"), 0600)
	if x := NewManager(path).View(); x.Enabled || x.ConfigurationError == "" {
		t.Fatal("malformed config not fail closed")
	}
}
func TestBrokerPartialReplacementBoundedAndClearDoesNotResurrect(t *testing.T) {
	b := NewBroker()
	defer b.Clear()
	epoch := b.Epoch()
	b.Publish(Row{ID: "one", Text: "hel"}, epoch)
	at := b.Snapshot().Rows[0].At
	b.Publish(Row{ID: "one", Text: "hello", Final: true}, epoch)
	s := b.Snapshot()
	if len(s.Rows) != 1 || s.Rows[0].Text != "hello" || !s.Rows[0].At.Equal(at) {
		t.Fatal("partial was appended or reordered")
	}
	for i := 0; i < 205; i++ {
		b.Publish(Row{ID: fmt.Sprint(i), Text: "fixture"}, epoch)
	}
	if len(b.Snapshot().Rows) != 200 {
		t.Fatal("unbounded transcript")
	}
	b.Clear()
	b.Publish(Row{ID: "one", Translation: "late"}, epoch)
	if len(b.Snapshot().Rows) != 0 {
		t.Fatal("late translation resurrected clear")
	}
}

func TestSlowTranslationDoesNotReplaceNewerRecognition(t *testing.T) {
	b := NewBroker()
	defer b.Clear()
	epoch := b.Epoch()
	b.Publish(Row{ID: "a", Text: "Hello"}, epoch)
	b.Publish(Row{ID: "a", Text: "Hello again", Final: true}, epoch)
	b.Translate("a", "Hello", "旧译文", "", epoch)
	row := b.Snapshot().Rows[0]
	if row.Text != "Hello again" || row.Translation != "" {
		t.Fatal("stale translation replaced new ASR")
	}
	b.Translate("a", "Hello again", "又见面了", "", epoch)
	if b.Snapshot().Rows[0].Translation != "又见面了" {
		t.Fatal("current translation not applied")
	}
	b.Clear()
	b.Translate("a", "Hello again", "late", "", epoch)
	if len(b.Snapshot().Rows) != 0 {
		t.Fatal("cleared row resurrected")
	}
}

func TestLocalFailurePreservesOriginalAndSurfacesError(t *testing.T) {
	us, _, e := parseRecognition("local", websocket.TextMessage, []byte(`{"type":"caption","id":"1","text":"Hello","translation":"","final":true,"error":"本机文字翻译失败"}`))
	if e != nil || len(us) != 1 || us[0].text != "Hello" || us[0].error == "" {
		t.Fatal("local error lost original")
	}
}
func TestCloudPartialFinalDedupAndStreamingTranslation(t *testing.T) {
	var calls atomic.Int32
	requestOK := make(chan bool, 10)
	mt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var d map[string]any
		json.NewDecoder(r.Body).Decode(&d)
		requestOK <- r.Header.Get("Authorization") == "Bearer mt-fixture" && d["translation_options"].(map[string]any)["target_lang"] == "Chinese"
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer mt.Close()
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer asr-fixture" {
			w.WriteHeader(401)
			return
		}
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		var d map[string]any
		if c.ReadJSON(&d) != nil {
			return
		}
		if d["header"].(map[string]any)["action"] != "run-task" {
			return
		}
		c.WriteJSON(map[string]any{"header": map[string]string{"event": "task-started"}})
		for _, final := range []bool{false, true, true} {
			c.WriteJSON(map[string]any{"header": map[string]string{"event": "result-generated"}, "payload": map[string]any{"output": map[string]any{"sentence": map[string]any{"sentence_id": 1, "begin_time": 0, "text": "Hello", "sentence_end": final}}}})
		}
		for {
			if _, _, e = c.ReadMessage(); e != nil {
				return
			}
		}
	}))
	defer ws.Close()
	cfg := Defaults()
	cfg.Provider = "qwen"
	cfg.Enabled = true
	p := cfg.Profiles["qwen"]
	p.ASREndpoint = "ws" + strings.TrimPrefix(ws.URL, "http")
	p.ASRKey = "asr-fixture"
	p.TranslationEndpoint = mt.URL
	p.TranslationKey = "mt-fixture"
	cfg.Profiles["qwen"] = p
	b := NewBroker()
	defer b.Clear()
	stream := NewStream(cfg, b, "media", "remote")
	defer stream.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rows := b.Snapshot().Rows
		if len(rows) == 1 && rows[0].Translation == "你好" {
			if calls.Load() != 1 || !rows[0].Final {
				t.Fatal("duplicate final translated repeatedly")
			}
			if !<-requestOK {
				t.Fatal("incorrect translation auth or target")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("streamed translation not published")
}
func TestDoubaoWireAndDefiniteUpdates(t *testing.T) {
	body := mustJSON(map[string]any{"result": map[string]any{"utterances": []map[string]any{{"text": "Hello", "start_time": 12, "definite": false}, {"text": "你好", "start_time": 88, "definite": true}}}})
	packet := doubaoPacket(9, 1, 1, body)
	us, ready, e := parseRecognition("doubao", websocket.BinaryMessage, packet)
	if e != nil || !ready || len(us) != 2 || us[0].final || !us[1].final || us[0].id != "12" {
		t.Fatal("incorrect definite parsing", e)
	}
	binary.BigEndian.PutUint32(packet[8:], 99999)
	if _, e = doubaoPayload(packet); e == nil {
		t.Fatal("accepted truncated payload")
	}
	for i := 0; i < 12; i++ {
		if _, e = doubaoPayload(packet[:i]); e == nil {
			t.Fatal("accepted short frame")
		}
	}
	if targetLanguage("你好，我能听到你") != "English" || targetLanguage("Can you hear me?") != "Chinese" {
		t.Fatal("incorrect translation direction")
	}
}
