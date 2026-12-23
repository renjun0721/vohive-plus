package imscore

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/iniwex5/vowifi-go/internal/vowifi/logging"
)

const giffgaffPortSUnavailable = "giffgaff_port_s_register_503"

// Share candidate cooldowns and replacement validation, not Vodafone-specific
// SMS-report or idle-downlink policies.
func usesPortSRegistrarRecovery(cfg *IMSConfig) bool {
	return usesVodafoneUKPortSResetRecovery(cfg) ||
		(cfg != nil && strings.TrimSpace(cfg.CarrierPresetID) == giffgaffCarrierPresetID)
}

// A confirmed dead push flow plus REGISTER 503 is different from an idle flow
// or an unrelated failed periodic refresh. Try another P-CSCF while preserving
// the failed server's Retry-After. Never keep advertising the dead SMS binding.
func (s *Service) queueGiffgaffPortSUnavailable(err error) bool {
	if s == nil || s.cfg == nil || strings.TrimSpace(s.cfg.CarrierPresetID) != giffgaffCarrierPresetID {
		return false
	}
	var response *registerResponseError
	if !errors.As(err, &response) || response.statusCode != 503 {
		return false
	}
	registrar := s.currentPortSRecoveryRegistrar()
	registrationGeneration := s.registrationGeneration.Load()
	closed := s.capturePortSSession()
	if registrar == "" || closed.generation == 0 || closed.connected ||
		(closed.lastCloseKind != portSClosePeerReset && closed.lastCloseKind != portSCloseTimeout) ||
		s.portSPushReady.Load() || s.udpDownlinkProven.Load() || s.stopped() {
		return false
	}
	if !s.pcscfRecoveryPending.CompareAndSwap(false, true) {
		return true
	}
	if !s.startPCSCFRecovery(func() {
		defer s.finishPCSCFRecovery()
		if !s.lockVoiceSafeRecoveryRegistration() {
			return
		}
		defer s.registerMu.Unlock()
		s.recoverGiffgaffPortSUnavailableLocked(registrar, registrationGeneration, closed, err)
	}) {
		s.finishPCSCFRecovery()
	}
	return true
}

// Revalidate under the same locks used when accepting a replacement push flow.
// The callback may have waited for REGISTER or StopCurrent before reaching here.
func (s *Service) recoverGiffgaffPortSUnavailableLocked(registrar string, registrationGeneration uint64, closed portSSessionSnapshot, cause error) {
	s.mu.Lock()
	s.protectedConnMu.Lock()
	current := s.capturePortSSession()
	if s.stopped() || s.registrar != registrar || s.registrationGeneration.Load() != registrationGeneration || current.generation != closed.generation ||
		current.closedAt != closed.closedAt || current.connected || s.portSPushReady.Load() ||
		s.udpDownlinkProven.Load() || s.hasCurrentTrackedPortSLocked(registrar) {
		s.protectedConnMu.Unlock()
		s.mu.Unlock()
		return
	}
	penalty := s.markVodafoneRegistrarFailure(registrar, giffgaffPortSUnavailable, cause)
	next := s.advanceAvailableRegistrarLocked()
	s.protectedConnMu.Unlock()
	s.mu.Unlock()
	s.resetPortSRecoveryBackoff()
	s.portSReconnectWaiting.Store(false)
	logging.Info("giffgaff 短信推送断开且重注册返回503，开始切换可用IMS服务器",
		"device", s.DeviceID(), "previous", registrar, "next", next,
		"retry_not_before", penalty.retryNotBefore)
	failure := portSFailoverCause{reason: giffgaffPortSUnavailable, observedAt: closed.closedAt,
		deprioritizedUntil: penalty.deprioritizedUntil}
	if next == "" {
		s.requestFreshRuntimeAfterPortSFailure(registrar, failure, "no eligible alternate P-CSCF")
		return
	}
	s.recoverPortSOnAlternate(registrar, next, failure)
}

// Shared penalty state survives the runtime replacement. Do not reset a
// server's cooldown just by rebuilding the tunnel or the IMS service.
func (s *Service) giffgaffRecoveryRetryError(err error) error {
	if s.cfg == nil || strings.TrimSpace(s.cfg.CarrierPresetID) != giffgaffCarrierPresetID {
		return err
	}
	now := time.Now()
	s.mu.RLock()
	candidates := append([]string(nil), s.registrarCandidates...)
	s.mu.RUnlock()
	states := s.registrarPenalties.states(now)
	retryAt := now
	// Exhausting this tunnel's P-CSCF set does not mean a fresh ePDG will
	// assign the same addresses. Permit one discovery per shared recovery
	// round, then wait if the new set is still unavailable. No REGISTER may
	// be sent to an old address before its own Retry-After expires.
	s.registrarPenalties.mu.Lock()
	s.registrarPenalties.ensureDownlinkRoundLocked()
	s.registrarPenalties.mu.Unlock()
	plan := s.planDownlinkRound(candidates, s.currentPortSRecoveryRegistrar())
	if plan.rediscover {
		return &registrarRecoveryRetryError{err: fmt.Errorf("giffgaff SMS path rediscovery: %w", err), retryAt: now}
	}
	if _, available := preferredRegistrarIndex(candidates, 0, states); !available {
		retryAt = earliestRegistrarAvailability(candidates, states)
	}
	if plan.retryAt.After(retryAt) {
		retryAt = plan.retryAt
	}
	return &registrarRecoveryRetryError{err: fmt.Errorf("giffgaff SMS path recovery: %w", err), retryAt: retryAt}
}
