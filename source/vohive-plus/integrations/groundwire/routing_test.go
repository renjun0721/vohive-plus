package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

func TestDialSelectionPreservesDefaultAndRejectsUnknown(t *testing.T) {
	a := Account{Username: "fixture", DeviceID: "default", DialRoutes: map[string]DialRoute{"2": {DeviceID: "second", Label: "Smart"}}}
	for _, tc := range []struct{ dial, device, callee string }{
		{"+4412345", "default", "+4412345"}, {"*2*+6312345", "second", "+6312345"},
	} {
		selected, callee, err := a.selectOutbound(tc.dial)
		if err != nil || selected.DeviceID != tc.device || callee != tc.callee || selected.Username != a.Username {
			t.Fatalf("wrong route for %q", tc.dial)
		}
	}
	for _, dial := range []string{"*9*12345", "*02*12345", "*2*", "*2*123*456", "*2*123#", "*2*abc", "*2", "abc"} {
		if _, _, err := a.selectOutbound(dial); err == nil {
			t.Fatalf("unsafe fallback for %q", dial)
		}
	}
	if a.DeviceID != "default" {
		t.Fatal("route changed account default")
	}
}

func TestAllDevicesReservationsRemainIsolated(t *testing.T) {
	f := setupFixture(t)
	a := f.b.accounts["fixture"]
	a.AllDevices = true
	first, err := f.b.reserve(a.forDevice("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.b.reserve(a.forDevice("second"))
	if err != nil {
		t.Fatal(err)
	}
	first.end(false)
	f.b.mu.Lock()
	left := f.b.devices["second"] == second && f.b.devices["first"] == nil
	f.b.mu.Unlock()
	if !left {
		t.Fatal("ending one SIM altered another SIM's call")
	}
	if _, err = f.b.reserve(a.forDevice("second")); err == nil {
		t.Fatal("busy device reserved twice")
	}
	second.end(false)
}

func TestAllDevicesIncomingUsesActualSIMAndKeepsCallerNumber(t *testing.T) {
	for _, device := range []string{"fake", "second", "newly-added-device"} {
		t.Run(device, func(t *testing.T) {
			f := setupFixture(t)
			a := f.b.accounts["fixture"]
			a.AllDevices = true
			a.DialRoutes = map[string]DialRoute{"1": {DeviceID: "fake", Label: "giffgaff"}, "2": {DeviceID: "second", Label: "Smart"}}
			f.b.accounts["fixture"] = a
			f.register(t)
			v := CallView{CallID: "multi-in", DeviceID: device, Direction: "inbound", Peer: "12345", Status: "ringing"}
			f.mu.Lock()
			f.call = &v
			f.mu.Unlock()
			go f.b.incoming(v)
			var d *sipgo.DialogServerSession
			select {
			case d = <-f.incoming:
			case <-time.After(8 * time.Second):
				t.Fatal("catch-all did not ring")
			}
			defer d.Close()
			from := d.InviteRequest.From()
			label := device
			if device == "fake" {
				label = "giffgaff"
			}
			if device == "second" {
				label = "Smart"
			}
			if from.Address.User != "12345" || !strings.Contains(from.DisplayName, label) {
				t.Fatal("caller number or SIM label lost")
			}
			wait(t, func() bool { return f.answers.Load() == 1 })
			f.testAudioForDevice(t, device)
			f.b.mu.Lock()
			c := f.b.devices[device]
			wrong := f.b.devices["fake"]
			f.b.mu.Unlock()
			if c == nil || (device != "fake" && wrong != nil) || c.account.DeviceID != device {
				t.Fatal("incoming reserved the default SIM")
			}
			f.b.onEvent(PhoneEvent{Call: CallView{CallID: v.CallID, DeviceID: device, Status: "completed"}})
			wait(t, func() bool { return d.LoadState() == sip.DialogStateEnded })
			wait(t, func() bool { f.b.mu.Lock(); defer f.b.mu.Unlock(); return len(f.b.devices) == 0 })
		})
	}
}

func TestSingleDeviceAccountDoesNotReceiveOtherSIM(t *testing.T) {
	f := setupFixture(t)
	f.register(t)
	v := CallView{CallID: "other-sim", DeviceID: "second", Direction: "inbound", Status: "ringing"}
	f.mu.Lock()
	f.call = &v
	f.mu.Unlock()
	f.b.incoming(v)
	if f.mediaCreated.Load() != 0 {
		t.Fatal("single-device account received another SIM")
	}
}

func TestDialPrefixIsAuthenticatedThenStrippedBeforeCarrierAPI(t *testing.T) {
	f := setupFixture(t)
	a := f.b.accounts["fixture"]
	a.AllDevices = true
	a.DialRoutes = map[string]DialRoute{"2": {DeviceID: "second", Label: "Smart"}}
	f.b.accounts["fixture"] = a
	created := make(chan map[string]string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/api/phone/calls" {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				http.Error(w, "body", 400)
				return
			}
			created <- body
			v := CallView{CallID: "selected-out", DeviceID: body["device_id"], Status: "connected", Direction: "outbound"}
			f.mu.Lock()
			f.call = &v
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(v)
			return
		}
		f.handleAPI(w, r)
	}))
	defer api.Close()
	f.b.api.base = api.URL
	f.register(t)
	cache := sipgo.NewDialogClientCache(f.client, f.contact)
	uri := f.uri
	uri.User = "*2*12345"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req := sip.NewRequest(sip.INVITE, uri)
	req.SetTransport("tls")
	req.SetBody(f.SDP())
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	d, err := cache.WriteInvite(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = d.WaitAnswer(ctx, sipgo.AnswerOptions{Username: "fixture", Password: f.password}); err != nil {
		t.Fatal(err)
	}
	if err = d.Ack(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-created:
		if body["device_id"] != "second" || body["callee"] != "12345" {
			t.Fatal("prefix or wrong SIM reached carrier API")
		}
	case <-ctx.Done():
		t.Fatal("no carrier request")
	}
	f.testAudioForDevice(t, "second")
	if err = d.Bye(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return f.deletes.Load() == 1 })
}
