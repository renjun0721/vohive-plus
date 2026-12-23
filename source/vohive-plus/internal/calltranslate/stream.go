package calltranslate

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Status struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}
type Stream struct {
	ctx    context.Context
	cancel context.CancelFunc
	input  chan []int16
	mu     sync.Mutex
	output []int16
	status Status
	conn   *websocket.Conn
	once   sync.Once
}

func NewStream(parent context.Context, cfg Config, language string) *Stream {
	ctx, cancel := context.WithTimeout(parent, time.Duration(cfg.MaxMinutes)*time.Minute)
	s := &Stream{ctx: ctx, cancel: cancel, input: make(chan []int16, 250), status: Status{State: "connecting"}}
	go s.run(cfg, language)
	return s
}
func (s *Stream) Status() Status { s.mu.Lock(); defer s.mu.Unlock(); return s.status }
func (s *Stream) fail(message string) {
	s.mu.Lock()
	if s.status.State != "off" {
		s.status = Status{State: "error", Error: message}
		s.output = nil
	}
	s.mu.Unlock()
	s.cancel()
}
func (s *Stream) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.status = Status{State: "off"}
		s.output = nil
		c := s.conn
		s.mu.Unlock()
		s.cancel()
		if c != nil {
			_ = c.Close()
		}
	})
}

// Push never waits for a cloud service in an RTP forwarding goroutine.
func (s *Stream) Push(pcm []int16) {
	if s.ctx.Err() != nil {
		return
	}
	select {
	case s.input <- append([]int16(nil), pcm...):
	default:
		s.fail("翻译发送积压，请关闭后重试")
	}
}
func (s *Stream) Take(samples int) []int16 {
	out := make([]int16, samples)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.State != "translating" {
		return out
	}
	n := copy(out, s.output)
	copy(s.output, s.output[n:])
	s.output = s.output[:len(s.output)-n]
	return out
}
func (s *Stream) run(cfg Config, language string) {
	if language != "zh" && language != "en" {
		s.fail("不支持的翻译语言")
		return
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil {
		s.fail("翻译服务地址无效")
		return
	}
	q := u.Query()
	q.Set("model", cfg.Model)
	u.RawQuery = q.Encode()
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 8 * time.Second}
	header := http.Header{}
	if cfg.APIKey != "" && !cfg.IsLocal() {
		header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	conn, response, err := dialer.DialContext(s.ctx, u.String(), header)
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	if err != nil {
		message := "翻译服务连接失败，请检查地址和网络"
		if cfg.IsLocal() {
			message = "本机离线翻译服务连接失败，请先检查本机服务状态"
		}
		if response != nil {
			switch response.StatusCode {
			case 401, 403:
				message = "翻译服务认证失败，请检查密钥"
			case 429:
				message = "翻译服务配额不足或请求过多"
			case 503:
				if cfg.IsLocal() {
					message = "本机离线翻译服务繁忙，请关闭其他翻译通话后重试"
				}
			}
		}
		s.fail(message)
		return
	}
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		conn.Close()
		return
	}
	s.conn = conn
	s.mu.Unlock()
	defer conn.Close()
	// Cancellation closes the socket to unblock both cloud reads and writes.
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-s.ctx.Done():
			conn.Close()
		case <-finished:
		}
	}()
	conn.SetReadLimit(1 << 20)
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err = conn.WriteJSON(map[string]any{"type": "session.update", "session": map[string]any{"audio": map[string]any{"output": map[string]string{"language": language}}}})
	if err != nil {
		s.fail("翻译会话配置失败")
		return
	}
	var down downsampler
	// Wait for the server's acknowledgement before sending speech.
	for {
		var event struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		}
		if err = conn.ReadJSON(&event); err != nil {
			break
		}
		switch event.Type {
		case "session.updated":
			conn.SetReadDeadline(time.Time{})
			s.mu.Lock()
			start := s.status.State == "connecting"
			if start {
				s.status = Status{State: "translating"}
			}
			s.mu.Unlock()
			if start {
				go s.send(conn)
			}
		case "session.output_audio.delta":
			raw, e := base64.StdEncoding.DecodeString(event.Delta)
			if e != nil {
				s.fail("翻译服务返回无效音频")
				return
			}
			pcm := down.convert(raw)
			s.mu.Lock()
			overflow := len(s.output)+len(pcm) > 8000*5
			if !overflow && s.status.State == "translating" {
				s.output = append(s.output, pcm...)
			}
			s.mu.Unlock()
			if overflow {
				s.fail("翻译播放积压，请关闭后重试")
				return
			}
		case "error":
			if cfg.IsLocal() {
				s.fail("本机离线翻译处理失败，请检查模型服务或关闭后重试")
			} else {
				s.fail("翻译服务返回错误，请检查模型、权限及配额")
			}
			return
		case "session.closed":
			s.fail("翻译会话已结束，请关闭后重试")
			return
		}
	}
	if s.ctx.Err() == nil {
		s.fail("翻译连接中断，请关闭后重试")
	} else if errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		s.fail("已达到本次翻译时长上限")
	}
}
func (s *Stream) send(conn *websocket.Conn) {
	var up upsampler
	batch := make([]int16, 0, 800)
	for {
		select {
		case pcm := <-s.input:
			batch = append(batch, pcm...)
			if len(batch) < 800 {
				continue
			}
			conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			if err := conn.WriteJSON(map[string]string{"type": "session.input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(up.convert(batch))}); err != nil {
				s.fail("翻译发送中断，请关闭后重试")
				return
			}
			batch = batch[:0]
		case <-s.ctx.Done():
			return
		}
	}
}
