package voice

import (
	"strconv"
	"strings"
)

// Log only numeric causes and fixed categories, never arbitrary carrier text,
// phone numbers, dialog identities, or the full SIP message.
func networkByeReasonSummary(reason string) (int, string) {
	cause := 0
	for _, part := range strings.Split(reason, ";") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		if strings.EqualFold(key, "cause") {
			n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(value), "\""))
			if err == nil && n >= 0 && n <= 999 {
				cause = n
			}
		}
	}
	lower := strings.ToLower(reason)
	switch {
	case strings.TrimSpace(reason) == "":
		return cause, "absent"
	case strings.Contains(lower, "rtcp"):
		return cause, "rtcp"
	case strings.Contains(lower, "rtp"):
		return cause, "rtp"
	case strings.Contains(lower, "timer") || strings.Contains(lower, "timeout"):
		return cause, "timer"
	case strings.Contains(lower, "session"):
		return cause, "session"
	default:
		return cause, "other"
	}
}
