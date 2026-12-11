package imscore

import (
	"github.com/emiago/sipgo/sip"
	"strings"
	"testing"
)

func TestIMSQuotedViaTokenPreservesResponseBranch(t *testing.T) {
	const branch = "z9hG4bK-test-operator-transaction"
	for _, name := range []string{"Via", "v"} {
		raw := "INVITE sip:user@ims.example SIP/2.0\r\n" + name + ": SIP/2.0/TCP [2001:db8::4]:6060;oc-algo=\"LOSS\";oc;branch=" + branch + "\r\nFrom: <sip:a@ims.example>;tag=remote\r\nTo: <sip:b@ims.example>\r\nCall-ID: quoted-via-test\r\nCSeq: 1 INVITE\r\nContent-Length: 0\r\n\r\n"
		message, err := parseSIPMessage(raw)
		if err != nil {
			t.Fatal(err)
		}
		request := message.(*sip.Request)
		if got := request.Via().Params.GetOr("oc-algo", ""); got != "LOSS" {
			t.Fatalf("algorithm=%q params=%v", got, request.Via().Params)
		}
		if got := request.Via().Params.GetOr("branch", ""); got != branch {
			t.Fatalf("branch=%q want=%q", got, branch)
		}
		if len(request.Via().Params) != 3 {
			t.Fatalf("corrupted parameters: %#v", request.Via().Params)
		}
		response := sip.NewResponseFromRequest(request, 200, "OK", nil)
		serialized := response.String()
		if strings.Count(response.Via().Value(), "branch=") != 1 {
			t.Fatalf("response branch duplicated: %s", response.Via().Value())
		}
		reparsed, err := parseSIPMessage(serialized)
		if err != nil {
			t.Fatal(err)
		}
		if got := reparsed.(*sip.Response).Via().Params.GetOr("branch", ""); got != branch {
			t.Fatalf("response branch changed=%q", got)
		}
	}
}
