package imscore

import (
	"context"
	"time"
)

// Only periodic maintenance uses this cancellable lock; explicit registration
// and P-CSCF recovery keep their existing ownership and exit semantics.
func (s *Service) lockMaintenanceRegistration(ctx context.Context) bool {
	for {
		select {
		case <-s.stop:
			return false
		case <-ctx.Done():
			return false
		default:
		}
		if s.registerMu.TryLock() {
			select {
			case <-s.stop:
				s.registerMu.Unlock()
				return false
			case <-ctx.Done():
				s.registerMu.Unlock()
				return false
			default:
				return true
			}
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-s.stop:
			timer.Stop()
			return false
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}
