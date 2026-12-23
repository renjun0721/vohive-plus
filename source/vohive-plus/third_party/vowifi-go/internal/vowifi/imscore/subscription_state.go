package imscore

import "time"

// A locked view of the two independent subscription usages. Keep the existing
// diagnostic fields, but share lifecycle transitions rather than duplicating them.
type subscriptionFields struct {
	lifecycle     *subscriptionLifecycle
	dialog        *registrationSubscriptionDialog
	closed        *bool
	expires       *time.Duration
	refreshAt     *time.Time
	lastAttemptAt *time.Time
	lastOKAt      *time.Time
	lastErr       *string
	mwi           bool
	refreshLimit  time.Duration
}

func (s *Service) subscriptionFieldsLocked(mwi bool) subscriptionFields {
	if mwi {
		return subscriptionFields{
			lifecycle: &s.mwiSubscriptionLifecycle, dialog: &s.mwiSubscriptionDialog,
			closed: &s.mwiSubscriptionClosed, expires: &s.mwiSubscriptionExpires,
			refreshAt: &s.mwiSubscriptionRefreshAt, lastAttemptAt: &s.mwiSubscriptionLastAttemptAt,
			lastOKAt: &s.mwiSubscriptionLastOKAt, lastErr: &s.mwiSubscriptionLastErr, mwi: true,
		}
	}
	return subscriptionFields{
		lifecycle: &s.subscriptionLifecycle, dialog: &s.subscriptionDialog,
		closed: &s.subscriptionClosed, expires: &s.subscriptionExpires,
		refreshAt: &s.subscriptionRefreshAt, lastAttemptAt: &s.subscriptionLastAttemptAt,
		lastOKAt: &s.subscriptionLastOKAt, lastErr: &s.subscriptionLastErr,
		refreshLimit: s.reginfoPushRefreshLimit(),
	}
}

func (f subscriptionFields) refreshDelay(expires time.Duration) time.Duration {
	if f.mwi {
		return mwiSubscriptionRefreshDelay(expires)
	}
	delay := subscriptionRefreshDelay(expires)
	// Refresh the existing dialog rather than rotating the registration/SA.
	// Keep the negotiated expiry and all failure Retry-After gates intact.
	if f.refreshLimit > 0 && delay > f.refreshLimit && f.lifecycle.retryAt.IsZero() && !f.retryBlocked() {
		return f.refreshLimit
	}
	return delay
}

// These profiles repeatedly lost idle reverse TCP flows. Vodafone DE also
// rejects the resulting authenticated REGISTER refresh with 403; retain its
// accepted subscription and exercise the downlink before the idle flow dies.
// RFC 6665 allows an in-dialog subscription refresh and requires a NOTIFY,
// providing legitimate downlink traffic instead of unacknowledged port-s CRLF.
// This is a carrier-scoped interoperability trial, not a generic SIP timer.
func (s *Service) reginfoPushRefreshLimit() time.Duration {
	if s == nil || s.cfg == nil {
		return 0
	}
	switch s.cfg.CarrierPresetID {
	case giffgaffCarrierPresetID, "smart_ph_51503", "vodafone_de_26202":
		return 90 * time.Second
	default:
		return 0
	}
}

func (f subscriptionFields) setExpiry(now time.Time, expires time.Duration) {
	*f.expires = expires
	f.lifecycle.expiresAt = now.Add(expires)
	*f.refreshAt = now.Add(f.refreshDelay(expires))
}

func (f subscriptionFields) terminate(reason string) {
	// Invalidate requests built before termination without retiring already
	// accepted NOTIFY bodies belonging to the same IMS registration.
	f.lifecycle.usageGeneration++
	*f.closed = true
	*f.dialog = registrationSubscriptionDialog{}
	*f.expires = 0
	*f.refreshAt = time.Time{}
	*f.lastErr = reason
	f.lifecycle.expiresAt = time.Time{}
	f.lifecycle.notifyDeadline = time.Time{}
	f.lifecycle.retryAt = time.Time{}
}

func (f subscriptionFields) scheduleRetry(at time.Time) {
	f.lifecycle.retryAt = at
	*f.refreshAt = at
}

func (f subscriptionFields) retryBlocked() bool {
	return f.lifecycle.rejectedStatus != 0 || f.lifecycle.blockedReason != "" || f.lifecycle.unsubscribing
}
