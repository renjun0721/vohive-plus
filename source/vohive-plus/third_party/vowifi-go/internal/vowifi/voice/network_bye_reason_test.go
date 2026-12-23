package voice

import "testing"

func TestNetworkByeReasonSummaryDoesNotExposeCarrierText(t *testing.T) {
	for _, test := range []struct {
		raw   string
		code  int
		class string
	}{
		{"", 0, "absent"},
		{`Q.850;cause=102;text="Recovery on timer expiry"`, 102, "timer"},
		{`SIP;cause=408;text="RTCP timeout"`, 408, "rtcp"},
		{`Q.850;cause=16;text="Normal call clearing"`, 16, "other"},
		{`Q.850;cause=bad;text="private caller identity"`, 0, "other"},
	} {
		code, class := networkByeReasonSummary(test.raw)
		if code != test.code || class != test.class {
			t.Errorf("summary = %d/%s, want %d/%s", code, class, test.code, test.class)
		}
	}
}
