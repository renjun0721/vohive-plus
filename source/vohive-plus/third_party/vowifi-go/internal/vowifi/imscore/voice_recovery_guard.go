package imscore

import (
	"github.com/iniwex5/vowifi-go/internal/vowifi/logging"
	"time"
)

const voiceRecoveryPoll = 250 * time.Millisecond
const voiceRecoveryWatchDelay = 15 * time.Second

// Dialogs belong to this IMS service/SIM only; a call on another modem must
// not hold up this modem's SMS recovery. Normal registration refresh and
// real transport-fatal recovery remain separate from P-CSCF replacement.
func (s *Service) hasActiveVoiceDialogs() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	registry := s.dialogRegistry
	s.mu.RUnlock()
	return registry != nil && registry.len() > 0
}

// Do not hold registerMu while waiting: ordinary registration refresh,
// existing dialog BYE and StopCurrent must remain able to progress.
func (s *Service) lockVoiceSafeRecoveryRegistration() bool {
	for {
		for s.hasActiveVoiceDialogs() {
			if s.stopped() {
				return false
			}
			logging.WarnRate("ims-voice-recovery-deferred-"+s.DeviceID(), 30*time.Second,
				"IMS SMS recovery deferred until active voice dialogs finish", "device", s.DeviceID())
			timer := time.NewTimer(voiceRecoveryPoll)
			select {
			case <-s.stop:
				timer.Stop()
				return false
			case <-timer.C:
			}
		}
		s.registerMu.Lock()
		// Preserve StopCurrent's join with already queued registration work.
		if s.stopped() {
			s.registerMu.Unlock()
			return false
		}
		if !s.hasActiveVoiceDialogs() {
			return true
		}
		s.registerMu.Unlock()
	}
}

func (s *Service) deferPortSWatchForVoice() bool {
	if !s.hasActiveVoiceDialogs() {
		return false
	}
	s.portSReconnectWaiting.Store(true)
	s.schedulePortSReconnectWatchAt(time.Now().Add(voiceRecoveryWatchDelay))
	logging.WarnRate("ims-voice-watch-deferred-"+s.DeviceID(), 30*time.Second,
		"IMS SMS push recovery waiting for voice call to finish", "device", s.DeviceID())
	return true
}
