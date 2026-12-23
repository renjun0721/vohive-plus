package imscore

import (
	"errors"
	"fmt"
	"github.com/emiago/sipgo/sip"
	"testing"
	"time"
)

func TestCarrierPushRefreshKeepsNegotiatedExpiry(t *testing.T) {
	for _, carrier := range []string{giffgaffCarrierPresetID, "smart_ph_51503", "vodafone_de_26202", "other"} {
		for _, mwi := range []bool{false, true} {
			for _, expiry := range []time.Duration{time.Hour, time.Minute} {
				t.Run(fmt.Sprintf("%s/mwi=%v/%s", carrier, mwi, expiry), func(t *testing.T) {
					s := newSubscriptionLifecycleTestService(t, nil)
					s.cfg.CarrierPresetID = carrier
					f := s.subscriptionFieldsLocked(mwi)
					now := time.Now()
					f.setExpiry(now, expiry)
					want := subscriptionRefreshDelay(expiry)
					if mwi {
						want = mwiSubscriptionRefreshDelay(expiry)
					} else if carrier != "other" && want > 90*time.Second {
						want = 90 * time.Second
					}
					if *f.expires != expiry || !f.lifecycle.expiresAt.Equal(now.Add(expiry)) || !f.refreshAt.Equal(now.Add(want)) {
						t.Fatalf("expiry or refresh changed unexpectedly: expires=%s refresh=%s", *f.expires, f.refreshAt.Sub(now))
					}
				})
			}
		}
	}
}

func TestCarrierPushRefreshPreservesDialogAndRetryAfter(t *testing.T) {
	for _, carrier := range []string{giffgaffCarrierPresetID, "smart_ph_51503", "vodafone_de_26202"} {
		t.Run(carrier, func(t *testing.T) {
			s := newSubscriptionLifecycleTestService(t, nil)
			s.cfg.CarrierPresetID = carrier
			initial := beginProtocolSubscription(t, s, false)
			message, err := parseSIPMessage(subscriptionWireResponse(initial.request.String(), 200, "Expires: 3600\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			initial.response = message.(*sip.Response)
			if err = s.recordSubscriptionUsageResult(initial, false); err != nil {
				t.Fatal(err)
			}
			if _, status := s.acceptSubscriptionNotification(notifyForSubscription(initial.request, "active;expires=3600", 1)); status != 200 {
				t.Fatal(status)
			}
			f := s.subscriptionFieldsLocked(false)
			if d := time.Until(*f.refreshAt); d < 89*time.Second || d > 90*time.Second {
				t.Fatalf("refresh delay=%s", d)
			}
			expiresAt := f.lifecycle.expiresAt
			refresh := beginProtocolSubscription(t, s, false)
			if refresh.request.CallID().Value() != initial.request.CallID().Value() || refresh.request.CSeq().SeqNo != initial.request.CSeq().SeqNo+1 || toHeaderTag(refresh.request.To()) == "" {
				t.Fatal("refresh must reuse the established dialog and consume a new CSeq")
			}
			if rawSIPHeaderValue(refresh.request.String(), "Expires") != "3600" {
				t.Fatal("refresh shortened requested expiry")
			}
			refresh.response = sip.NewResponse(503, "Service Unavailable")
			refresh.response.AppendHeader(sip.NewHeader("Retry-After", "7200"))
			refresh.err = errors.New("SUBSCRIBE rejected with status 503")
			if s.recordSubscriptionUsageResult(refresh, false) == nil {
				t.Fatal("503 hidden")
			}
			if *f.closed || !f.lifecycle.expiresAt.Equal(expiresAt) || time.Until(*f.refreshAt) < 119*time.Minute || !f.refreshAt.Equal(f.lifecycle.retryAt) {
				t.Fatal("failure changed expiry or shortened Retry-After")
			}
			if f.refreshDelay(time.Hour) == 90*time.Second {
				t.Fatal("pending Retry-After must disable early refresh")
			}
		})
	}
}

// A carrier-specific fix must not change other Vodafone countries or turn a
// subscription rejection into a rapid request loop.
func TestVodafoneDEPushRefreshScopeAndRejection(t *testing.T) {
	for _, carrier := range []string{"vodafone_uk_23415", "vodafone_nl_20404", "telekom_de_26201", ""} {
		s := newSubscriptionLifecycleTestService(t, nil)
		s.cfg.CarrierPresetID = carrier
		if got := s.reginfoPushRefreshLimit(); got != 0 {
			t.Fatalf("unrelated carrier %q got refresh limit %s", carrier, got)
		}
	}
	s := newSubscriptionLifecycleTestService(t, nil)
	s.cfg.CarrierPresetID = "vodafone_de_26202"
	for _, state := range []string{"rejected", "blocked", "unsubscribing"} {
		t.Run(state, func(t *testing.T) {
			f := s.subscriptionFieldsLocked(false)
			f.lifecycle.rejectedStatus = 0
			f.lifecycle.blockedReason = ""
			f.lifecycle.unsubscribing = false
			switch state {
			case "rejected":
				f.lifecycle.rejectedStatus = 403
			case "blocked":
				f.lifecycle.blockedReason = "carrier policy"
			case "unsubscribing":
				f.lifecycle.unsubscribing = true
			}
			if got := f.refreshDelay(time.Hour); got != subscriptionRefreshDelay(time.Hour) {
				t.Fatalf("%s bypassed lifecycle gate: %s", state, got)
			}
		})
	}
}
