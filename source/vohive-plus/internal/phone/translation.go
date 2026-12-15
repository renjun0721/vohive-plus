package phone

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/yibaiba/hideck/internal/calltranslate"
)

type translationLegs struct {
	incoming, outgoing *calltranslate.Stream
	lastOutgoing       time.Time
}
type TranslationStatus struct {
	MediaID  string               `json:"media_id"`
	Incoming calltranslate.Status `json:"incoming"`
	Outgoing calltranslate.Status `json:"outgoing"`
}
type TranslationSettings struct {
	calltranslate.View
	Sessions []TranslationStatus `json:"sessions"`
}

func (s *Service) TranslationSettings() TranslationSettings { return s.media.TranslationSettings() }
func (s *Service) UpdateTranslation(update calltranslate.Update) (TranslationSettings, error) {
	s.translationConfigMu.Lock()
	defer s.translationConfigMu.Unlock()
	if update.Enabled && s.media.captions.Snapshot().Enabled {
		return TranslationSettings{}, errors.New("请先关闭实时字幕，再开启语音互译")
	}
	if _, err := s.media.translation.Update(update); err != nil {
		return TranslationSettings{}, err
	}
	cfg := s.media.translation.Snapshot()
	s.media.mu.RLock()
	sessions := make([]*MediaSession, 0, len(s.media.sessions))
	for _, v := range s.media.sessions {
		sessions = append(sessions, v)
	}
	s.media.mu.RUnlock()
	for _, v := range sessions {
		v.configureTranslation(cfg)
	}
	return s.media.TranslationSettings(), nil
}
func (m *MediaManager) TranslationSettings() TranslationSettings {
	out := TranslationSettings{View: m.translation.View(), Sessions: []TranslationStatus{}}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.sessions {
		s.translationMu.RLock()
		status := TranslationStatus{MediaID: s.ID, Incoming: calltranslate.Status{State: "off"}, Outgoing: calltranslate.Status{State: "off"}}
		if s.translation != nil {
			if s.translation.incoming != nil {
				status.Incoming = s.translation.incoming.Status()
			}
			if s.translation.outgoing != nil {
				status.Outgoing = s.translation.outgoing.Status()
			}
		}
		s.translationMu.RUnlock()
		out.Sessions = append(out.Sessions, status)
	}
	return out
}
func (s *MediaSession) configureTranslation(cfg calltranslate.Config) {
	s.translationMu.Lock()
	defer s.translationMu.Unlock()
	if s.translationManager != nil {
		cfg = s.translationManager.Snapshot()
	}
	if s.translation != nil {
		if s.translation.incoming != nil {
			s.translation.incoming.Close()
		}
		if s.translation.outgoing != nil {
			s.translation.outgoing.Close()
		}
		s.translation = nil
	}
	s.mu.RLock()
	attached := s.attached
	s.mu.RUnlock()
	if !cfg.Enabled || !attached || sessionClosed(s.closed) {
		return
	}
	ctx := context.Background()
	legs := &translationLegs{}
	if cfg.Incoming {
		legs.incoming = calltranslate.NewStream(ctx, cfg, "zh")
	}
	if cfg.Outgoing && !s.receiveOnly {
		legs.outgoing = calltranslate.NewStream(ctx, cfg, "en")
	}
	s.translation = legs
}
func (s *MediaSession) closeTranslation() {
	s.translationMu.Lock()
	defer s.translationMu.Unlock()
	if s.translation != nil {
		if s.translation.incoming != nil {
			s.translation.incoming.Close()
		}
		if s.translation.outgoing != nil {
			s.translation.outgoing.Close()
		}
		s.translation = nil
	}
}

// Called with translationMu held. Only original input enters the model;
// synthetic speech is taken from a separate output queue and never fed back.
func (s *MediaSession) translatedDownlink(original []byte) ([]byte, bool) {
	if s.translation == nil || s.translation.incoming == nil {
		return original, false
	}
	if len(original) == 0 {
		original = make([]byte, browserSamplesPerFrame)
		for i := range original {
			original[i] = 0xff
		}
	}
	s.translation.incoming.Push(decodePCMU(original))
	return encodePCMU(s.translation.incoming.Take(browserSamplesPerFrame)), true
}
func (s *MediaSession) writeTranslationDownlink(clock *browserRTPClock) bool {
	s.translationMu.RLock()
	defer s.translationMu.RUnlock()
	if s.translation == nil || s.translation.incoming == nil {
		return false
	}
	payload, _ := s.translatedDownlink(nil)
	if !clock.started {
		return true
	}
	packet := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: pcmPayloadType}, Payload: payload}
	clock.stamp(packet, len(payload))
	s.recordMixedFrame(mixFromIMS, payload)
	if s.track.WriteRTP(packet) == nil {
		s.fromIMS.Add(1)
	}
	return true
}
func (s *MediaSession) forwardTranslationUplink() {
	ticker := time.NewTicker(jitterTick)
	defer ticker.Stop()
	var sequence uint16
	var timestamp uint32
	for {
		select {
		case now := <-ticker.C:
			s.translationMu.RLock()
			legs := s.translation
			if legs != nil && legs.outgoing != nil {
				// Source RTP can pause when a microphone is muted; keep the model clock moving.
				if now.Sub(legs.lastOutgoing) > 40*time.Millisecond {
					legs.outgoing.Push(make([]int16, browserSamplesPerFrame))
				}
				payload := encodePCMU(legs.outgoing.Take(browserSamplesPerFrame))
				endpoint, codec, ok := s.endpoint()
				if ok {
					s.recordMixedFrame(mixToIMS, payload)
					if encoded, err := browserPayloadForIMS(payload, endpoint, codec); err == nil {
						sequence++
						timestamp += uint32(endpoint.ClockRate / audioFramesPerSecond)
						packet := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: endpoint.PayloadType, SequenceNumber: sequence, Timestamp: timestamp, SSRC: 0x54524e53}, Payload: encoded}
						if raw, err := packet.Marshal(); err == nil {
							if _, err = s.rtpConn.WriteToUDP(raw, endpoint.Address); err == nil {
								s.toIMS.Add(1)
							}
						}
					}
				}
			}
			s.translationMu.RUnlock()
		case <-s.closed:
			return
		}
	}
}

// Embed a separate mutex: changing translation waits for an in-flight RTP write,
// so no queued AI audio can be emitted after the off operation has returned.
type translationLock = sync.RWMutex
