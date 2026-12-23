package imscore

// subscriptionPackageBlockReason keeps optional carrier services independent of
// registration, calls and SMS. Vodafone DE repeatedly rejects message-summary
// with 480 shortly before tearing down the protected IMS flow; suppress this
// optional voicemail indicator until interoperability is established.
func (s *Service) subscriptionPackageBlockReason(mwi bool) string {
	if mwi && s.cfg.CarrierPresetID == "vodafone_de_26202" {
		return "Vodafone DE message-summary subscription disabled for IMS compatibility"
	}
	return ""
}
