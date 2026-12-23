package imscore

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestVodafoneDEMWISuppressedAcrossRegistrationRefresh(t *testing.T) {
	s := newSubscriptionLifecycleTestService(t, nil)
	s.cfg.CarrierPresetID = "vodafone_de_26202"
	for range 3 {
		s.mu.Lock()
		s.trackSubscriptionRegistrationLocked(time.Hour)
		s.mu.Unlock()
		if start, reason := s.prepareSubscriptionStart(true); start || !strings.Contains(reason, "Vodafone DE") {
			t.Fatalf("MWI start = %t, reason = %q", start, reason)
		}
		if _, err := s.beginSubscriptionAttempt(true, false); err == nil {
			t.Fatal("direct MWI attempt bypassed carrier guard")
		}
		if err := s.sendSubscribeMWI(context.Background()); err == nil || !strings.Contains(err.Error(), "Vodafone DE") {
			t.Fatalf("direct MWI send was not suppressed: %v", err)
		}
	}
	if start, reason := s.prepareSubscriptionStart(false); !start {
		t.Fatalf("reginfo suppressed: %s", reason)
	}
	if _, err := s.beginSubscriptionAttempt(false, false); err != nil {
		t.Fatalf("reginfo attempt blocked: %v", err)
	}
	if _, err := s.beginSubscriptionAttempt(true, true); err != nil {
		t.Fatalf("unsubscribe cleanup blocked: %v", err)
	}
}

func TestVodafoneDEMWITimersCannotScheduleRetry(t *testing.T) {
	s := newSubscriptionLifecycleTestService(t, nil)
	s.cfg.CarrierPresetID = "vodafone_de_26202"
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.subscriptionFieldsLocked(true)
	f.lifecycle.context = s.subscriptionContextLocked()
	f.lifecycle.started = true
	f.lifecycle.retryAt = now.Add(-time.Second)
	f.lifecycle.notifyDeadline = now.Add(-time.Second)
	if s.subscriptionDueLocked(true, now) {
		t.Fatal("disabled MWI scheduled")
	}
	if wake := s.nextSubscriptionWakeLocked(now); !wake.After(now) {
		t.Fatal("disabled MWI caused timer spin")
	}
	s.expireSubscriptionTimersLocked(now)
	if f.lifecycle.retryAt != now.Add(-time.Second) {
		t.Fatal("disabled MWI timer changed retry state")
	}
	f.lifecycle.notifyDeadline = time.Time{}
	if s.subscriptionDueLocked(true, now) {
		t.Fatal("disabled MWI backoff retry scheduled")
	}
	if !s.subscriptionDueLocked(false, now) {
		t.Fatal("reginfo maintenance disabled")
	}
}

func TestCarrierMWIStillAvailableOutsideVodafoneDE(t *testing.T) {
	for _, carrier := range []string{"", "giffgaff_uk_23410", "smart_ph_51503", "2degrees_nz_53024", "vodafone_uk_23415"} {
		t.Run(carrier, func(t *testing.T) {
			s := newSubscriptionLifecycleTestService(t, nil)
			s.cfg.CarrierPresetID = carrier
			if start, reason := s.prepareSubscriptionStart(true); !start {
				t.Fatal(reason)
			}
			if _, err := s.beginSubscriptionAttempt(true, false); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVodafoneDESMSDeliveryWithoutMWI(t *testing.T) {
	s, subscriber, outbound := newInboundSMSTestService(t)
	s.cfg.CarrierPresetID = "vodafone_de_26202"
	if start, _ := s.prepareSubscriptionStart(true); start {
		t.Fatal("MWI enabled")
	}
	body := inboundRPData(t, 0x25, "+447700900123", "subscription compatibility")
	dispatchInboundRaw(t, s, inboundSMSRequest(t, imsSMSContentType, body))
	select {
	case <-subscriber.events:
	case <-time.After(time.Second):
		t.Fatal("MWI suppression blocked incoming SMS")
	}
	_ = waitForOutboundSMSControl(t, outbound)
	select {
	case err := <-s.RegistrationErrors():
		t.Fatalf("MWI suppression caused IMS recovery: %v", err)
	default:
	}
}
