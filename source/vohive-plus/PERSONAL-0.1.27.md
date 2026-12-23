# VoHive Plus 0.1.27-personal-classic

Based on complete 0.1.26. Fixes IMS RTP/RTCP socket allocation: SDP advertises RTCP at RTP+1, so the IMS userspace listener must reserve that exact adjacent port instead of another unrelated ephemeral port. Retries are bounded to 32, failed RTP sockets are closed, and no mismatched pair is published.

Regression demonstrates the old mismatch on IPv4 and IPv6, then verifies actual UDP delivery to the advertised port. Additional tests cover retry and socket cleanup on permanent RTCP binding failure. The IPv6-network recording fixture now honors requested ports while retaining the original IPv6 delegation assertion and adding a port assertion.

0.1.26 alone did not solve the user's release: another giffgaff/Tello inbound call ended at 60 seconds, network BYE SIP cause=480, negotiated Session-Expires=1800, Min-SE=300, refresher=uac. This rules out a normal 60-second negotiated session timer. The socket mismatch is a separately reproduced defect; its relationship to the carrier release still requires a real longer call, and a different originating carrier has not yet been tested.

No frontend, codec, routing, PassWall, notification, device selection, eSIM or other personal customization changes.

During final validation, existing browser audio fixtures intermittently failed ICE establishment on this multi-interface router in both 0.1.26 and the candidate. Their same-process peer fixtures now use explicit loopback UDP and loopback ICE candidates. All real ICE/DTLS, codec, audio transport, receive-only continuity and recording assertions remain; no production browser networking settings or test deadlines changed. IPv4 and IPv6 IMS socket delivery remain separately tested.
