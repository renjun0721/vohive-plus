package imscore

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGiffgaffDeadPush503RegistersOnAlternate(t *testing.T) {
	first, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	firstSeen, secondSeen := make(chan string, 8), make(chan string, 8)
	go serveRegisterStatus(first, 200, firstSeen)
	go serveRegisterStatus(second, 200, secondSeen)
	cfg := registerTransportTestConfig("udp", first.LocalAddr().String()+";"+second.LocalAddr().String())
	cfg.CarrierPresetID = giffgaffCarrierPresetID
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopCurrent()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Register(ctx); err != nil {
		t.Fatal(err)
	}
	<-firstSeen
	closeTestPortS(t, s, syscall.ECONNRESET)
	s.portSReconnectWaiting.Store(true)
	s.portSRecoveryPending.Store(true)
	s.registerMu.Lock()
	s.completePortSRecovery(registerResponseErrorWithRetryAfter(t, "3600"), true)
	s.registerMu.Unlock()
	select {
	case <-secondSeen:
	case <-ctx.Done():
		t.Fatal("alternate P-CSCF never received REGISTER")
	}
	waitForPortSCondition(t, func() bool { return !s.pcscfRecoveryPending.Load() })
	if got := s.StatusCurrent(); got.Registrar != second.LocalAddr().String() || got.RegistrationGeneration != 2 {
		t.Fatalf("replacement not registered: %+v", got)
	}
	entry := s.registrarPenalties.states(time.Now())[first.LocalAddr().String()]
	if entry.retryNotBefore.Before(time.Now().Add(3599 * time.Second)) {
		t.Fatal("lost failed server Retry-After")
	}
	select {
	case <-firstSeen:
		t.Fatal("reused unavailable original P-CSCF")
	default:
	}
}

func TestGiffgaffDeadPush503WithoutAlternatePreservesRetryAcrossRuntime(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	s.registrarCandidates = []string{s.registrar}
	closeTestPortS(t, s, syscall.ECONNRESET)
	s.portSReconnectWaiting.Store(true)
	s.portSRecoveryPending.Store(true)
	s.completePortSRecovery(registerResponseErrorWithRetryAfter(t, "600"), true)
	select {
	case err := <-s.RegistrationErrors():
		var scheduled interface{ RetryAt() time.Time }
		if !errors.As(err, &scheduled) || scheduled.RetryAt().After(time.Now().Add(time.Second)) {
			t.Fatalf("first fresh P-CSCF discovery was not allowed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dead SMS binding was retained")
	}
	if s.RegState() == regRegistered {
		t.Fatal("unusable SMS registration still advertised")
	}
	entry := s.registrarPenalties.states(time.Now())[s.registrar]
	if time.Until(entry.retryNotBefore) < 599*time.Second {
		t.Fatal("old server lost its Retry-After during discovery")
	}
	// A genuinely new P-CSCF assigned by the fresh tunnel is eligible even
	// while the original P-CSCF remains in its Retry-After cooldown.
	replacement := newProtectedKeepaliveTestService(t)
	replacement.cfg.CarrierPresetID = giffgaffCarrierPresetID
	replacement.registrarPenalties = s.registrarPenalties
	replacement.registrarCandidates = []string{"127.0.0.2:5060"}
	if target, err := replacement.selectRegistrarCandidate(context.Background(), "udp"); err != nil || target != "127.0.0.2:5060" {
		t.Fatalf("newly discovered server was blocked: %q %v", target, err)
	}
	// A rediscovered set with only the same old server must now wait, not
	// repeatedly rebuild the tunnel or REGISTER during the server cooldown.
	err := s.giffgaffRecoveryRetryError(errors.New("same assigned P-CSCF"))
	var scheduled interface{ RetryAt() time.Time }
	if !errors.As(err, &scheduled) || time.Until(scheduled.RetryAt()) < 599*time.Second {
		t.Fatal("exhausted discovery round bypassed cooldown")
	}
}

func TestGiffgaffPushRecoveryIsCarrierErrorAndFlowScoped(t *testing.T) {
	for _, tc := range []struct {
		name, preset string
		close        error
		response     error
	}{
		{"other carrier", vodafoneUKCarrierPresetID, syscall.ECONNRESET, registerResponseErrorWithRetryAfter(t, "600")},
		{"clean eof", giffgaffCarrierPresetID, io.EOF, registerResponseErrorWithRetryAfter(t, "600")},
		{"transport failure", giffgaffCarrierPresetID, syscall.ECONNRESET, io.ErrUnexpectedEOF},
		{"forbidden", giffgaffCarrierPresetID, syscall.ECONNRESET, &registerResponseError{statusCode: 403}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newProtectedKeepaliveTestService(t)
			s.cfg.CarrierPresetID = tc.preset
			s.registrar = "pcscf-a.example:5060"
			closeTestPortS(t, s, tc.close)
			if s.queueGiffgaffPortSUnavailable(tc.response) {
				t.Fatal("unrelated recovery was intercepted")
			}
		})
	}
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	if s.queueGiffgaffPortSUnavailable(registerResponseErrorWithRetryAfter(t, "600")) {
		t.Fatal("periodic 503 without a dead flow caused failover")
	}
}

func TestGiffgaffQueuedRecoveryCannotReplaceReopenedFlow(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	closeTestPortS(t, s, syscall.ECONNRESET)
	s.registerMu.Lock()
	if !s.queueGiffgaffPortSUnavailable(registerResponseErrorWithRetryAfter(t, "600")) {
		s.registerMu.Unlock()
		t.Fatal("recovery not queued")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s.recordPortSOpened(a, time.Now())
	s.registerMu.Unlock()
	waitForPortSCondition(t, func() bool { return !s.pcscfRecoveryPending.Load() })
	if s.registrarPenalties.recoveryInProgress() {
		t.Fatal("stale failure penalized reopened flow")
	}
	select {
	case err := <-s.RegistrationErrors():
		t.Fatalf("reopened path was discarded: %v", err)
	default:
	}
}

func TestGiffgaffReplacementFailureRetainsSharedCooldown(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	s.registrarCandidates = []string{s.registrar}
	s.markVodafoneRegistrarFailure(s.registrar, giffgaffPortSUnavailable, registerResponseErrorWithRetryAfter(t, "600"))
	err := s.scheduleInitialRecoveryFailure(registerResponseErrorWithRetryAfter(t, "900"))
	var scheduled interface{ RetryAt() time.Time }
	if !errors.As(err, &scheduled) || time.Until(scheduled.RetryAt()) < 899*time.Second {
		t.Fatal("replacement restarted failed candidate without cooldown")
	}
	if !strings.Contains(err.Error(), "next P-CSCF") {
		t.Fatal(err)
	}
}

func TestGiffgaffQueuedRecoveryCannotCrossRegistrationGeneration(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	closeTestPortS(t, s, syscall.ECONNRESET)
	s.registerMu.Lock()
	if !s.queueGiffgaffPortSUnavailable(registerResponseErrorWithRetryAfter(t, "600")) {
		s.registerMu.Unlock()
		t.Fatal("recovery not queued")
	}
	s.registrationGeneration.Add(1)
	s.registerMu.Unlock()
	waitForPortSCondition(t, func() bool { return !s.pcscfRecoveryPending.Load() })
	if s.registrarPenalties.recoveryInProgress() {
		t.Fatal("old 503 penalized a newer registration")
	}
}
