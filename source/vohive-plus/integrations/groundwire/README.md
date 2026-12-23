# Groundwire private SIP bridge

Independent experimental sidecar for the existing VoHive Plus authenticated phone API. It does not replace the production VoHive binary, modem policies or carrier proxies.

## Installation on this router (2026-12-10)

- Binary: `/usr/local/bin/vohive-groundwire`
- Private runtime configuration: `/etc/vohive-groundwire/config.json` (root, 0600; never copy into the repository)
- Independent procd service: `/etc/init.d/vohive-groundwire`, enabled
- SIP TLS: `vohive.721609.xyz:15061`
- Certificate: `/etc/vohive-https/local.pem`; loaded on each TLS handshake so renewal does not require restarting calls
- Health: `http://127.0.0.1:18776/`
- RTP: UDP 62000–62031, IPv4, PCMU/G.711u; SIP INFO and telephone-event DTMF
- Initial account: `giffgaff`, bound exclusively to device `白色ec20`; password is in the private runtime configuration

Only loopback, 192.168.100.0/24 and Tailscale IPv4 sources are accepted. RTP destination must match the SIP peer address. Loon/Tailscale address translation still requires a real handset test. Do not enable external push registration against this private listener: Acrobits SIPIS cannot reach it merely because the phone has Tailscale.

## Groundwire initial settings

Add a generic SIP account, username/auth user `giffgaff`, domain `vohive.721609.xyz:15061`, transport TLS (sip). Use PCMU/G.711u, 20 ms packet time, standard foreground incoming calls. Disable Secure Calls/SRTP for this initial private-network implementation; keep TLS certificate verification enabled. Do not configure STUN/public media addresses for the LAN test.

## Verification

Seven automated tests pass with Go race detection, followed by `go vet` and a static build. Coverage includes digest replay rejection, TLS registration, outbound/inbound bidirectional media, remote hangup, incoming rejection without answering the modem, historical event suppression and reservation cleanup. Fixtures use synthetic calls and local fake VoHive/WebRTC endpoints; no actual carrier call is made.

Production TLS was verified against the system trust store and returned SIP 200 to OPTIONS. Read-only preflight found no active calls and all three devices in Wi-Fi mode with airplane mode enabled, cellular data disabled and SMS ready. PassWall and production VoHive were not restarted.

At initial deployment, real handset behavior was unverified; subsequent results are recorded below. Hold/re-INVITE, SRTP, public SIPIS push and IPv6 RTP are not implemented. A failed create-call HTTP request is never automatically redialed; ambiguous backend completion remains a recovery limitation.

### Handset test and local ICE adjustment (2026-12-10)

The real iPhone registered from 192.168.100.121. A roughly 26-second incoming call had bidirectional audio: 1,259 handset RTP packets accepted/forwarded, zero source rejections, 597 packets forwarded to the handset. Packet counts alone cannot establish loss because of possible silence suppression. User reports several seconds of delay hearing the remote caller. Earlier calls also coincided with carrier IMS transport timeouts, so foreground audio success does not establish long-call reliability.

The sidecar now gathers backend WebRTC candidates only on loopback and this router's LAN IPv4 address, avoiding unrelated WAN/tunnel interfaces. Eight tests pass with race detection and `go vet`. New diagnostics report the selected candidate pair, maximum downlink arrival gap and extra RTP clock-relative lag after the first packet; these do not measure absolute carrier one-way latency. Real latency improvement remains to be tested. Previous binary: `/etc/vohive-groundwire/bridge-before-local-ice`. Only the bridge was restarted while idle; carrier proxy and production VoHive were not changed. Background/locked-screen delivery remains unverified.

### Backend public relay correction

The next real call (22:46) still selected the remote VPS 129.150.57.185:61580 despite local-only candidate gathering. It accepted 1,581 handset packets but forwarded only 108 downlink packets; user reported silence. The carrier registration also timed out when the call ended. Neither the source filter change nor the packet counts establish the cause of silence.

Production VoHive advertises `webrtc_public_host: 129.150.57.185` while its UDP mux is bound on the router's port 61580. The sidecar now supports optional `api_media_address`, restricted to IPv4 loopback and a valid unprivileged port. Its private configuration sets `127.0.0.1:61580`. This replaces this sidecar's backend remote ICE candidates only, retaining the ICE/DTLS credentials and leaving the main browser configuration untouched. A new integration test publishes an unreachable public candidate from a real local Pion UDP mux, verifies the selected remote pair is loopback and verifies echoed RTP reaches the handset. Ten tests pass with race detection plus `go vet`. Deployed while idle. Actual handset audio/latency after this correction still requires testing; no claim that the carrier timeout is fixed.

## Build / rollback

From this directory: `go test -race ./...`, `go vet ./...`, `CGO_ENABLED=0 go build -trimpath -o vohive-groundwire .`.

To remove the integration from service, stop and disable **only** `vohive-groundwire`. Existing browser calls and carrier configuration remain managed by VoHive. Never restart PassWall as part of this integration.

## 2026-12-12: One account for all devices

An account with `all_devices: true` accepts verified live incoming calls from every backend device, including devices added later. Each call reserves/releases the actual event device rather than the account's default device. An exact-device registered account takes priority over a catch-all account when both exist. The SIP From user remains the original validated caller number; the display name includes the configured device label (or device ID for a new device).

The existing `device_id` remains the default outbound device. Optional account `dial_routes` maps keys 1–99 to `{device_id, label}`. Dial `*N*number` to choose one route; digest authentication still verifies the original URI, then the prefix is removed before the carrier API call. Unknown/malformed prefixes fail with SIP484 and never fall back to the default SIM. No prefix preserves legacy dialing. Example: `*2*+631234567890` selects route2 and sends only `+631234567890` to the carrier.

Runtime routes: 1=giffgaff/EC25, 2=Smart/white EC20, 3=Personal/AK9563, 4=haha/black EC20, 5=bare EC20. Prefixes select these devices; a SIM/profile change does not silently rewrite the route table. Incoming catch-all does not require each device's own SIP account. The phone still uses the existing giffgaff username/password. Foreground standard incoming mode and all existing TLS/RTP source restrictions remain unchanged; this does not add public push, SRTP, hold or transfer support.

Coverage includes real TLS incoming/default/second/new-device delivery with caller identity and bidirectional RTP; real authenticated prefix dialing and API prefix stripping; per-device reservation cleanup; legacy single-device isolation; invalid prefix rejection and existing historical-event suppression.
