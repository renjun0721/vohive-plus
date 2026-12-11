package vowifihost

import (
	"context"
	"github.com/iniwex5/vowifi-go/runtimehost"
	"testing"
)

func TestPersonalRetiredRunnerCannotOverwriteReplacementStartup(t *testing.T) {
	m := NewManager()
	first := m.BeginStart("modem")
	observer := m.runtimeStateObserver("modem", first.Epoch, nil)
	m.InvalidateRuntime("modem", "replacement")
	next := m.BeginStart("modem")
	if !next.Accepted {
		t.Fatal("replacement start rejected")
	}
	m.RecordStartupState("modem", runtimehost.State{DeviceID: "modem", Phase: "replacement", SIMReady: true})
	observer.OnRuntimeHostEvent(context.Background(), runtimehost.Event{State: runtimehost.State{DeviceID: "modem", Phase: "retired", SIMReady: false}})
	state, ok := m.State("modem")
	if !ok || state.Phase != "replacement" || !state.SIMReady {
		t.Fatalf("retired event overwrote replacement: %+v", state)
	}
}
