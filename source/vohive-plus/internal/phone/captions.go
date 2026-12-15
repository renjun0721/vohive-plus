package phone

import (
	"errors"
	"github.com/yibaiba/hideck/internal/callcaption"
)

func (s *Service) CaptionSettings() callcaption.Settings   { return s.media.captions.View() }
func (s *Service) CaptionTranscript() callcaption.Snapshot { return s.media.captionBroker.Snapshot() }
func (s *Service) ClearCaptions()                          { s.media.captionBroker.Clear() }
func (s *Service) UpdateCaptions(u callcaption.Update) (callcaption.Settings, error) {
	s.translationConfigMu.Lock()
	defer s.translationConfigMu.Unlock()
	if u.Enabled && s.media.translation.Snapshot().Enabled {
		return callcaption.Settings{}, errors.New("请先关闭语音互译，再开启实时字幕")
	}
	view, e := s.media.captions.Update(u)
	if e != nil {
		return view, e
	}
	s.media.mu.RLock()
	sessions := make([]*MediaSession, 0, len(s.media.sessions))
	for _, session := range s.media.sessions {
		sessions = append(sessions, session)
	}
	s.media.mu.RUnlock()
	for _, session := range sessions {
		session.configureCaptions()
	}
	return view, nil
}
func (s *MediaSession) configureCaptions() {
	s.captionMu.Lock()
	defer s.captionMu.Unlock()
	for _, stream := range s.captions {
		stream.Close()
	}
	s.captions = nil
	if s.captionManager == nil || s.captionBroker == nil || sessionClosed(s.closed) {
		return
	}
	cfg := s.captionManager.Snapshot()
	s.mu.RLock()
	attached := s.attached
	s.mu.RUnlock()
	if !cfg.Enabled || !attached {
		return
	}
	s.captions = map[string]*callcaption.Stream{"remote": callcaption.NewStream(cfg, s.captionBroker, s.ID, "remote")}
	if !s.receiveOnly {
		s.captions["me"] = callcaption.NewStream(cfg, s.captionBroker, s.ID, "me")
	}
}
func (s *MediaSession) closeCaptions() {
	s.captionMu.Lock()
	defer s.captionMu.Unlock()
	for _, stream := range s.captions {
		stream.Close()
	}
	s.captions = nil
}
func (s *MediaSession) observeCaption(speaker string, pcmu []byte) {
	s.captionMu.RLock()
	defer s.captionMu.RUnlock()
	if stream := s.captions[speaker]; stream != nil {
		if len(pcmu) == 0 {
			stream.Push(make([]int16, browserSamplesPerFrame))
		} else {
			stream.Push(decodePCMU(pcmu))
		}
	}
}
