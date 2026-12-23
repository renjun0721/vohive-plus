package main

import (
	"github.com/pion/rtp"
	"sync"
	"time"
)

// This measures extra arrival delay after the first packet, not absolute
// carrier latency. Silence advances RTP time and does not count as lag.
type rtpArrivalTiming struct {
	mu             sync.Mutex
	started        bool
	ssrc, stamp    uint32
	first, last    time.Time
	maxGap, maxLag time.Duration
}

func (t *rtpArrivalTiming) observe(now time.Time, p *rtp.Packet) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.started || p.SSRC != t.ssrc {
		t.started, t.ssrc, t.stamp, t.first, t.last = true, p.SSRC, p.Timestamp, now, now
		return
	}
	if gap := now.Sub(t.last); gap > t.maxGap {
		t.maxGap = gap
	}
	mediaElapsed := time.Duration(uint32(p.Timestamp-t.stamp)) * time.Second / 8000
	if lag := now.Sub(t.first) - mediaElapsed; lag > t.maxLag {
		t.maxLag = lag
	}
	t.last = now
}
func (t *rtpArrivalTiming) snapshot() (time.Duration, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.maxGap, t.maxLag
}
