package main

import (
	"github.com/pion/rtp"
	"testing"
	"time"
)

func TestArrivalTimingDistinguishesSilenceAndStall(t *testing.T) {
	var clock rtpArrivalTiming
	start := time.Unix(1000, 0)
	packet := func(stamp uint32) *rtp.Packet { return &rtp.Packet{Header: rtp.Header{SSRC: 1, Timestamp: stamp}} }
	clock.observe(start, packet(100))
	clock.observe(start.Add(3*time.Second), packet(24100))
	_, lag := clock.snapshot()
	if lag != 0 {
		t.Fatalf("silence incorrectly counted as delay: %v", lag)
	}
	clock.observe(start.Add(5*time.Second), packet(24260))
	_, lag = clock.snapshot()
	if lag != 1980*time.Millisecond {
		t.Fatalf("stall not measured: %v", lag)
	}
}
