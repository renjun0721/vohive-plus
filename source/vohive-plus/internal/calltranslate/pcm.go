package calltranslate

import (
	"encoding/binary"
	"math"
)

// Audio is PCM16 mono: 8 kHz at the phone boundary, 24 kHz on the provider wire.
// The downsampler retains its low-pass history and byte/sample phase across deltas.
type downsampler struct {
	history   [31]float64
	at, phase int
	odd       byte
	hasOdd    bool
}

var filter = func() [31]float64 {
	var taps [31]float64
	sum := 0.0
	for i := range taps {
		x := float64(i - 15)
		v := 0.3
		if x != 0 {
			v = math.Sin(math.Pi*0.3*x) / (math.Pi * x)
		}
		v *= 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/30)
		taps[i] = v
		sum += v
	}
	for i := range taps {
		taps[i] /= sum
	}
	return taps
}()

func (d *downsampler) convert(raw []byte) []int16 {
	if d.hasOdd {
		raw = append([]byte{d.odd}, raw...)
		d.hasOdd = false
	}
	if len(raw)%2 != 0 {
		d.odd = raw[len(raw)-1]
		d.hasOdd = true
		raw = raw[:len(raw)-1]
	}
	out := make([]int16, 0, len(raw)/6)
	for i := 0; i < len(raw); i += 2 {
		d.history[d.at] = float64(int16(binary.LittleEndian.Uint16(raw[i:])))
		d.at = (d.at + 1) % len(d.history)
		d.phase++
		if d.phase != 3 {
			continue
		}
		d.phase = 0
		v := 0.0
		for k, tap := range filter {
			v += tap * d.history[(d.at-1-k+len(d.history))%len(d.history)]
		}
		if v > 32767 {
			v = 32767
		}
		if v < -32768 {
			v = -32768
		}
		out = append(out, int16(math.Round(v)))
	}
	return out
}

type upsampler struct {
	previous int16
	started  bool
}

func (u *upsampler) convert(pcm []int16) []byte {
	out := make([]byte, len(pcm)*6)
	for i, v := range pcm {
		if !u.started {
			u.previous = v
			u.started = true
		}
		for k := 0; k < 3; k++ {
			sample := (int(u.previous)*(2-k) + int(v)*(k+1)) / 3
			binary.LittleEndian.PutUint16(out[i*6+k*2:], uint16(int16(sample)))
		}
		u.previous = v
	}
	return out
}
