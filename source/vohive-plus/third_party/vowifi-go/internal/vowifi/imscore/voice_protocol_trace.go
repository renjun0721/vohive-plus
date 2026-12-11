package imscore

import (
	"os"
	"strings"

	"github.com/iniwex5/vowifi-go/internal/vowifi/logging"
)

// A temporary, device-specific marker enables diagnostics without logging SMS
// or REGISTER authentication. Removing the marker disables tracing immediately.
func (s *Service) traceVoiceProtocol(direction, raw string, writeErr error) {
	if s == nil || s.cfg == nil {
		return
	}
	marker, err := os.ReadFile("/app/data/voice-sip-trace.device")
	if err != nil || strings.TrimSpace(string(marker)) != strings.TrimSpace(s.cfg.DeviceID) {
		return
	}
	method := strings.ToUpper(sipRequestMethod(raw))
	if strings.HasPrefix(raw, "SIP/2.0 ") {
		fields := strings.Fields(rawSIPHeaderValue(raw, "CSeq"))
		if len(fields) == 2 {
			method = strings.ToUpper(fields[1])
		}
	}
	switch method {
	case "INVITE", "ACK", "BYE", "CANCEL", "PRACK", "UPDATE":
	default:
		return
	}
	message := ""
	if writeErr != nil {
		message = writeErr.Error()
	}
	logging.Info("临时通话信令诊断", "device", s.DeviceID(), "direction", direction,
		"method", method, "write_error", message, "raw", logging.RedactSIPRaw(raw))
}
