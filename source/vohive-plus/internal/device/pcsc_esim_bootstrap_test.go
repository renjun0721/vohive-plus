package device

import (
	"errors"
	"fmt"
	"testing"

	"github.com/yibaiba/hideck/internal/esim"
	"github.com/yibaiba/hideck/internal/pcsc"
)

func TestUnprovisionedPCSCEUICCRequiresConfirmedEID(t *testing.T) {
	valid := []esim.EUICCInfo{{EID: "89000000000000000000000000000001"}}
	for _, tc := range []struct {
		name        string
		identityErr error
		infos       []esim.EUICCInfo
		probeErr    error
		want        bool
		wantProbe   bool
	}{
		{"blank ICCID with EID", pcsc.ErrInvalidICCID, valid, nil, true, true},
		{"wrapped blank ICCID", fmt.Errorf("read: %w", pcsc.ErrInvalidICCID), valid, nil, true, true},
		{"no USIM with EID", pcsc.ErrUSIMUnavailable, valid, nil, true, true},
		{"ordinary card without EID", pcsc.ErrInvalidICCID, nil, nil, false, true},
		{"failed EID read", pcsc.ErrInvalidICCID, valid, errors.New("reader disconnected"), false, true},
		{"short EID", pcsc.ErrInvalidICCID, []esim.EUICCInfo{{EID: "89"}}, nil, false, true},
		{"non-numeric EID", pcsc.ErrInvalidICCID, []esim.EUICCInfo{{EID: "8900000000000000000000000000000x"}}, nil, false, true},
		{"PIN required", pcsc.ErrPINRequired, valid, nil, false, false},
		{"PIN retry blocked", pcsc.ErrPINRetryBlocked, valid, nil, false, false},
		{"no card", pcsc.ErrNoCard, valid, nil, false, false},
		{"transport failure", errors.New("transport timeout"), valid, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			got := canManageUnprovisionedPCSCEUICC(tc.identityErr, func() ([]esim.EUICCInfo, error) { called = true; return tc.infos, tc.probeErr })
			if got != tc.want || called != tc.wantProbe {
				t.Fatalf("got=%v probe=%v; want=%v probe=%v", got, called, tc.want, tc.wantProbe)
			}
		})
	}
}

func TestUnprovisionedEUICCMarkerRequiresVerificationAndNoIdentity(t *testing.T) {
	w := &Worker{}
	if w.IsUnprovisionedEUICC() {
		t.Fatal("unverified worker accepted")
	}
	w.pcscManagementOnly.Store(true)
	if !w.IsUnprovisionedEUICC() {
		t.Fatal("verified blank worker rejected")
	}
	w.state.Identity.ICCID = "8944000000000000501"
	if w.IsUnprovisionedEUICC() {
		t.Fatal("activated identity still blank")
	}
}
