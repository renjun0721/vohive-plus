package imscore

import (
	"context"
	"testing"
	"time"
)

func TestMaintenanceRegistrationQueueCancelsWithoutUnlockingOwner(t *testing.T) {
	s := newPortSTimeoutTestService(t)
	s.registerMu.Lock()
	defer s.registerMu.Unlock()
	done := make(chan struct{})
	go func() { s.refreshRegistration(); close(done) }()
	s.StopCurrent()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("maintenance waited on registration owner after stop")
	}
	if s.lockMaintenanceRegistration(context.Background()) {
		s.registerMu.Unlock()
		t.Fatal("stopped service acquired registration ownership")
	}
}

func TestMaintenanceRegistrationQueueHonorsCallerDeadline(t *testing.T) {
	s := newPortSTimeoutTestService(t)
	s.registerMu.Lock()
	defer s.registerMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if s.lockMaintenanceRegistration(ctx) {
		s.registerMu.Unlock()
		t.Fatal("acquired a held registration lock")
	}
	if ctx.Err() == nil {
		t.Fatal("returned before context deadline")
	}
}
