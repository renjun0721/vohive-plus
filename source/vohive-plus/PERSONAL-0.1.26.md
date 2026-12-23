# VoHive Plus 0.1.26-personal-classic

Based on the complete buildable 0.1.25 personal source. No frontend, device selection, USB, QMI/AT, eSIM, proxy routing, workflow, notification or modem configuration changes.

Voice RTCP fallback now uses successfully forwarded LAN RTCP activity to suppress duplicate fallback reports. Continuous RTP audio no longer suppresses RTCP. The browser bridge terminates WebRTC RTCP locally, so RTP activity cannot establish carrier-facing RTCP liveness. Existing fallback wire format and 10-second interval are retained; this is not a new RTCP sender/report implementation. Recovered struct prefixes remain intact.

Adds numeric/categorized carrier BYE diagnostics and negotiated inbound session-timer diagnostics without logging arbitrary carrier text, phone numbers or complete SIP messages. The application still reports remote_bye for a received BYE; carrier-originated release does not imply the human caller pressed hang up.

Three observed giffgaff incoming browser calls ended at 60 seconds with remote_bye while bidirectional RTP continued until release. The regression reproduces RTCP suppression in 0.1.25. Whether this defect caused those carrier releases requires a real call longer than two minutes after deployment; unit tests alone do not establish that.
