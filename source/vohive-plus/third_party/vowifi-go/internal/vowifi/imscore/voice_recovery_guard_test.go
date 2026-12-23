package imscore

import (
	"context"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestGiffgaffSMSRecoveryDoesNotRetireActiveVoiceDialog(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.cfg.CarrierPresetID = giffgaffCarrierPresetID
	s.registrar = "pcscf-a.example:5060"
	s.registrarCandidates = []string{s.registrar}
	closeTestPortS(t, s, syscall.ECONNRESET)
	s.dialogs().store(&imscoreDialogHandle{id: "active-voice", confirmed: true})
	s.portSReconnectWaiting.Store(true)
	s.portSRecoveryPending.Store(true)
	s.completePortSRecovery(registerResponseErrorWithRetryAfter(t, "600"), true)
	time.Sleep(50 * time.Millisecond)
	if s.RegState() != regRegistered {
		t.Fatal("SMS repair retired registration during an active voice call")
	}
	if s.currentPortSRecoveryRegistrar() != "pcscf-a.example:5060" {
		t.Fatal("active call's registrar changed")
	}
	select {
	case err := <-s.RegistrationErrors():
		t.Fatalf("SMS repair tore down the voice runtime: %v", err)
	default:
	}
}

func TestPortSWatchDefersRegisterDuringActiveVoice(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.portSReconnectWaiting.Store(true)
	s.dialogs().store(&imscoreDialogHandle{id: "active-voice", confirmed: true})
	s.schedulePortSReconnectWatchAt(time.Now())
	time.Sleep(50 * time.Millisecond)
	if s.reRegisterPending.Load() || s.portSRecoveryPending.Load() {
		t.Fatal("SMS watch started REGISTER during voice")
	}
	s.dialogs().delete("active-voice")
	s.schedulePortSReconnectWatchAt(time.Now())
	waitForPortSCondition(t, func() bool { return s.reRegisterPending.Load() })
}

func TestVoiceGuardDoesNotHoldRegisterLockAndWaitsForLastDialog(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.dialogs().store(&imscoreDialogHandle{id: "voice-1", confirmed: true})
	s.dialogs().store(&imscoreDialogHandle{id: "voice-2", confirmed: true})
	done := make(chan bool, 1)
	go func() {
		ok := s.lockVoiceSafeRecoveryRegistration()
		if ok {
			s.registerMu.Unlock()
		}
		done <- ok
	}()
	time.Sleep(20 * time.Millisecond)
	if !s.registerMu.TryLock() {
		t.Fatal("waiting recovery blocked ordinary REGISTER")
	}
	s.registerMu.Unlock()
	s.dialogs().delete("voice-1")
	select {
	case <-done:
		t.Fatal("first completed call released recovery while another was active")
	case <-time.After(30 * time.Millisecond):
	}
	s.dialogs().delete("voice-2")
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("idle recovery did not resume")
		}
	case <-time.After(time.Second):
		t.Fatal("recovery stayed deferred after all calls ended")
	}
}

func TestVoiceDeferredRecoveryCancelsOnStop(t *testing.T) {
	s := newProtectedKeepaliveTestService(t)
	s.dialogs().store(&imscoreDialogHandle{id: "active-voice", confirmed: true})
	done := make(chan bool, 1)
	go func() {
		ok := s.lockVoiceSafeRecoveryRegistration()
		if ok {
			s.registerMu.Unlock()
		}
		done <- ok
	}()
	time.Sleep(20 * time.Millisecond)
	s.StopCurrent()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("stopped service acquired recovery registration")
		}
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel deferred recovery")
	}
}

func TestGiffgaffDeferred503RecoveryResumesOnAlternateAfterCall(t *testing.T) {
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
	active := &imscoreDialogHandle{id: "active-voice", confirmed: true}
	s.dialogs().store(active)
	s.portSReconnectWaiting.Store(true)
	s.portSRecoveryPending.Store(true)
	s.registerMu.Lock()
	s.completePortSRecovery(registerResponseErrorWithRetryAfter(t, "3600"), true)
	s.registerMu.Unlock()
	time.Sleep(50 * time.Millisecond)
	if s.RegState() != regRegistered || s.StatusCurrent().RegistrationGeneration != 1 {
		t.Fatal("active voice binding was retired")
	}
	select {
	case <-secondSeen:
		t.Fatal("switched P-CSCF while call active")
	default:
	}
	if err := s.closeDialogHandle(active); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondSeen:
	case <-ctx.Done():
		t.Fatal("SMS recovery never resumed on alternate after call")
	}
	waitForPortSCondition(t, func() bool { return !s.pcscfRecoveryPending.Load() })
	if s.StatusCurrent().RegistrationGeneration != 2 {
		t.Fatal("replacement not registered")
	}
	penalty := s.registrarPenalties.states(time.Now())[first.LocalAddr().String()]
	if time.Until(penalty.retryNotBefore) < 3599*time.Second {
		t.Fatal("deferred recovery lost Retry-After")
	}
}
