# 0.1.43 Vodafone DE IMS compatibility

Vodafone DE message-summary (voicemail indicator) SUBSCRIBE receives SIP 480,
followed 2–49 seconds later by protected push TCP resets in 18 observed cycles.
The 0.1.42 reginfo refresh alone did not prevent the failures.

Suppress only Vodafone DE MWI start, direct send, retry and refresh timers.
Retain reginfo subscriptions, calls, SMS and unsubscribe cleanup. Other carriers
retain MWI. This is a controlled compatibility workaround; live stability must
be measured after deployment, and voicemail indicators are unavailable on DE.
