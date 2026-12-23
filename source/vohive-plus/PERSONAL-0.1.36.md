# 0.1.36: AMR payload type mapping

When an IMS offer contains several AMR or AMR-WB payload variants, the old
mapping matched codec name/rate/channels only. An alternative variant could
map into the payload type already selected by the local answer. The reverse
mapping then changed outbound RTP to the alternative's payload type while
leaving its encoded bytes unchanged. A loopback UDP regression demonstrates
negotiated AMR PT96 leaving the old relay as PT97.

Reserve compatible identity mappings before assigning other payloads, keep
the mapping one-to-one, and distinguish AMR packet layouts (octet alignment,
CRC, robust sorting and interleaving). Replace the complete relay mapping on
each negotiation so removed alternatives cannot retain stale reverse entries.
Inbound negotiation logs include only offered/selected codec metadata for
subsequent live diagnosis, without full SIP messages or credentials.

Regressions cover AMR/AMR-WB identities, distinct BE/OA mappings, incompatible
layouts, clearing old mappings and real UDP RTP in both directions.

This follows a Groundwire-to-giffgaff uplink quality report. The user confirmed
that an AMR sample captured before the relay rewrite sounds clear. Previous
call SDP and post-rewrite RTP were not captured, so that observation plus the
regression does not prove that this defect caused the reported carrier call.
Real Tello/Groundwire audio after the correction still needs handset testing.

The complete 0.1.35 personal baseline, classic UI, SIM policies and carrier
proxy settings are retained.
