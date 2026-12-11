package device

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/iniwex5/vowifi-go/runtimehost"
	"github.com/yibaiba/hideck/internal/config"
)

func TestPersonalRemoveWorkerPreservesHardwareWhileRunnerExits(t *testing.T) {
	previous := voWiFiStopWaitTimeout
	voWiFiStopWaitTimeout = 30 * time.Millisecond
	defer func() { voWiFiStopWaitTimeout = previous }()
	p := NewPool(&config.Config{})
	defer p.cancel()
	w := &Worker{ID: "personal-modem", stop: make(chan struct{})}
	p.workers[w.ID] = w
	release := make(chan struct{})
	defer close(release)
	inst := runtimehost.StartWithRunnerForTest(context.Background(), w.ID, func(ctx context.Context) error { <-ctx.Done(); <-release; return ctx.Err() })
	p.voWiFiHost().RuntimeStore().SetInstance(w.ID, inst)
	err := p.RemoveWorker(w.ID)
	if !errors.Is(err, runtimehost.ErrRunnerNotExited) {
		t.Fatalf("remove err=%v, want runner ownership error", err)
	}
	if p.GetWorker(w.ID) != w {
		t.Fatal("removed worker before old runner exited")
	}
	select {
	case <-w.stop:
		t.Fatal("closed worker resources while old runner still owned modem")
	default:
	}
	if p.voWiFiHost().Instance(w.ID) != inst {
		t.Fatal("lost old runner cancellation/status handle")
	}
}
