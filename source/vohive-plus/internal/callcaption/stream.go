package callcaption

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type utterance struct {
	id, text, translation string
	error                 string
	final                 bool
}
type job struct {
	row   Row
	epoch uint64
}
type Stream struct {
	ctx                    context.Context
	cancel                 context.CancelFunc
	once                   sync.Once
	input                  chan []int16
	jobs                   chan job
	cfg                    Config
	broker                 *Broker
	media, speaker, prefix string
	seen                   map[string]string
	mu                     sync.Mutex
	conn                   *websocket.Conn
	lastInput              time.Time
	lastTranslation        time.Time
	status                 string
}

func NewStream(c Config, b *Broker, media, speaker string) *Stream {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	s := &Stream{ctx: ctx, cancel: cancel, input: make(chan []int16, 150), jobs: make(chan job, 8), cfg: c, broker: b, media: media, speaker: speaker, prefix: fmt.Sprintf("%s:%s:%d:", media, speaker, time.Now().UnixNano()), status: "connecting", seen: map[string]string{}}
	s.state("connecting", "")
	go s.run()
	return s
}
func (s *Stream) state(state, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status == "closed" {
		return
	}
	s.status = state
	s.broker.State(StreamState{s.media, s.speaker, state, message})
}
func (s *Stream) fail() {
	if s.ctx.Err() == nil {
		s.state("error", "字幕处理失败，请检查服务配置或关闭后重试；通话原声不受影响")
		s.cancel()
	}
}
func (s *Stream) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.status = "closed"
		s.cancel()
		if s.conn != nil {
			s.conn.Close()
		}
		s.broker.State(StreamState{MediaID: s.media, Speaker: s.speaker, State: "closed"})
		s.mu.Unlock()
	})
}
func (s *Stream) Push(pcm []int16) {
	if s.ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	s.lastInput = time.Now()
	s.mu.Unlock()
	select {
	case s.input <- append([]int16(nil), pcm...):
	default:
		s.fail()
	}
}
func (s *Stream) emit(u utterance) {
	if s.ctx.Err() != nil || u.text == "" || len(u.text) > 6000 {
		return
	}
	signature := fmt.Sprint(u.text, "\x00", u.translation, u.final, u.error)
	s.mu.Lock()
	if s.seen[u.id] == signature {
		s.mu.Unlock()
		return
	}
	if len(s.seen) > 256 {
		s.seen = map[string]string{}
	}
	s.seen[u.id] = signature
	translateNow := s.cfg.Provider != "local" && (u.final || (len(u.text) >= 6 && time.Since(s.lastTranslation) >= 2*time.Second))
	if translateNow {
		s.lastTranslation = time.Now()
	}
	s.mu.Unlock()
	epoch := s.broker.Epoch()
	row := Row{ID: s.prefix + u.id, MediaID: s.media, Speaker: s.speaker, Text: u.text, Translation: u.translation, Error: u.error, Final: u.final}
	s.broker.Publish(row, epoch)
	if translateNow {
		select {
		case s.jobs <- job{row, epoch}:
		default:
			row.Error = "翻译积压，请稍后重试"
			s.broker.Publish(row, epoch)
		}
	}
}
func (s *Stream) run() {
	defer func() {
		s.mu.Lock()
		c := s.conn
		s.mu.Unlock()
		if c != nil {
			c.Close()
		}
	}()
	p := s.cfg.Profiles[s.cfg.Provider]
	endpoint := p.ASREndpoint
	headers := http.Header{}
	switch s.cfg.Provider {
	case "local":
		endpoint = LocalEndpoint
	case "qwen":
		headers.Set("Authorization", "Bearer "+p.ASRKey)
	case "doubao":
		if p.AppID != "" {
			headers.Set("X-Api-App-Key", p.AppID)
			headers.Set("X-Api-Access-Key", p.ASRKey)
		} else {
			headers.Set("X-Api-Key", p.ASRKey)
		}
		headers.Set("X-Api-Resource-Id", p.ResourceID)
		headers.Set("X-Api-Connect-Id", newTaskID())
	}
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 8 * time.Second}
	c, r, e := dialer.DialContext(s.ctx, endpoint, headers)
	if r != nil && r.Body != nil {
		r.Body.Close()
	}
	if e != nil {
		s.fail()
		return
	}
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		c.Close()
		return
	}
	s.conn = c
	s.mu.Unlock()
	go func() { <-s.ctx.Done(); c.Close() }()
	c.SetReadLimit(1 << 20)
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	task := newTaskID()
	switch s.cfg.Provider {
	case "local":
		e = c.WriteJSON(map[string]any{"type": "session.start", "sample_rate": 16000})
	case "qwen":
		e = c.WriteJSON(map[string]any{"header": map[string]string{"action": "run-task", "task_id": task, "streaming": "duplex"}, "payload": map[string]any{"task_group": "audio", "task": "asr", "function": "recognition", "model": p.ASRModel, "parameters": map[string]any{"format": "pcm", "sample_rate": 16000, "max_sentence_silence": 600, "heartbeat": true}, "input": map[string]any{}}})
	case "doubao":
		e = c.WriteMessage(websocket.BinaryMessage, doubaoPacket(1, 1, 1, mustJSON(map[string]any{"user": map[string]string{"uid": "vohive"}, "audio": map[string]any{"format": "pcm", "codec": "raw", "rate": 16000, "bits": 16, "channel": 1}, "request": map[string]any{"model_name": p.ASRModel, "enable_itn": true, "enable_punc": true, "show_utterances": true, "result_type": "full"}})))
	}
	if e != nil {
		s.fail()
		return
	}
	started := false
	go s.translateJobs()
	for {
		kind, raw, e := c.ReadMessage()
		if e != nil {
			s.fail()
			return
		}
		us, ready, e := parseRecognition(s.cfg.Provider, kind, raw)
		if e != nil {
			s.fail()
			return
		}
		if ready && !started {
			started = true
			c.SetReadDeadline(time.Time{})
			s.state("listening", "")
			go s.send(c)
		}
		for _, u := range us {
			s.emit(u)
		}
	}
}
func (s *Stream) send(c *websocket.Conn) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var pending []int16
	seq := int32(2)
	send := func(pcm []int16) bool {
		raw := make([]byte, len(pcm)*4)
		for i, v := range pcm {
			binary.LittleEndian.PutUint16(raw[i*4:], uint16(v))
			binary.LittleEndian.PutUint16(raw[i*4+2:], uint16(v))
		}
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		var e error
		if s.cfg.Provider == "local" {
			e = c.WriteJSON(map[string]string{"type": "audio", "audio": base64.StdEncoding.EncodeToString(raw)})
		} else if s.cfg.Provider == "doubao" {
			e = c.WriteMessage(websocket.BinaryMessage, doubaoPacket(2, seq, 0, raw))
			seq++
		} else {
			e = c.WriteMessage(websocket.BinaryMessage, raw)
		}
		if e != nil {
			s.fail()
			return false
		}
		return true
	}
	for {
		select {
		case p := <-s.input:
			pending = append(pending, p...)
			for len(pending) >= 800 {
				if !send(pending[:800]) {
					return
				}
				pending = pending[800:]
			}
		case <-ticker.C:
			s.mu.Lock()
			idle := time.Since(s.lastInput) > 150*time.Millisecond
			s.mu.Unlock()
			if idle {
				pending = append(pending, make([]int16, 800)...)
				if !send(pending[:800]) {
					return
				}
				pending = pending[800:]
			}
		case <-s.ctx.Done():
			return
		}
	}
}
