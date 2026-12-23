# 0.1.42: Vodafone Germany registration-event refresh

Base: 0.1.40-personal-classic. The separate 0.1.41 Vite worktree is unfinished and is not included.

The Vodafone Germany 262/02 preset now shares the existing giffgaff/Smart registration-event subscription refresh limit of 90 seconds. Refreshes reuse the established SIP dialog and CSeq progression, retain negotiated expiry, and respect rejection, unsubscribe and Retry-After gates. MWI and other carrier profiles retain their existing timing. IMS registration, security associations and ePDG sessions are not periodically restarted by this change.

Live baseline on 2026-12-18 showed successful SIM authentication, IKE and IMS registration, followed by peer-reset of the reverse TCP flow and authenticated re-REGISTER 403. Established reverse flows ranged from seconds to tens of minutes; the existing registration-side keepalive did not prevent this. This is a carrier-scoped interoperability trial, not proof that idle expiry is the sole cause of every reset. Persistent service after deployment and real inbound traffic require separate observation.

Tests extend the existing subscription wire/dialog and Retry-After coverage to Vodafone DE and verify unaffected carrier profiles and blocked subscription states. Frontend assets are unchanged.

Protocol reference: RFC 6665 §4.2.1.2 (refreshing a subscription triggers NOTIFY), https://www.rfc-editor.org/rfc/rfc6665.html#section-4.2.1.2 .
