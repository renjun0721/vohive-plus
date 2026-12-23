// Run against the local adapter with synthetic 8 kHz mono PCM16 wave fixtures.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/yibaiba/hideck/internal/calltranslate"
	"os"
	"sync"
	"time"
)

func waveSamples(path string) ([]int16, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 44 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, fmt.Errorf("not a PCM wave file")
	}
	valid := false
	for at := 12; at+8 <= len(raw); {
		size := int(binary.LittleEndian.Uint32(raw[at+4:]))
		end := at + 8 + size
		if end > len(raw) {
			return nil, fmt.Errorf("truncated wave chunk")
		}
		chunk := raw[at+8 : end]
		if string(raw[at:at+4]) == "fmt " && size >= 16 {
			valid = binary.LittleEndian.Uint16(chunk) == 1 && binary.LittleEndian.Uint16(chunk[2:]) == 1 && binary.LittleEndian.Uint32(chunk[4:]) == 8000 && binary.LittleEndian.Uint16(chunk[14:]) == 16
		}
		if string(raw[at:at+4]) == "data" {
			if !valid || len(chunk)%2 != 0 {
				return nil, fmt.Errorf("requires mono 8000 Hz PCM16")
			}
			samples := make([]int16, len(chunk)/2)
			for i := range samples {
				samples[i] = int16(binary.LittleEndian.Uint16(chunk[i*2:]))
			}
			return samples, nil
		}
		at = end + size%2
	}
	return nil, fmt.Errorf("missing wave data")
}
func check(path, target string) (map[string]any, error) {
	samples, err := waveSamples(path)
	if err != nil {
		return nil, err
	}
	cfg := calltranslate.Defaults()
	cfg.Endpoint = calltranslate.LocalEndpoint
	cfg.Model = calltranslate.LocalModel
	cfg.Enabled = true
	cfg.MaxMinutes = 1
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream := calltranslate.NewStream(ctx, cfg, target)
	defer stream.Close()
	for stream.Status().State != "translating" {
		if stream.Status().State == "error" {
			return nil, fmt.Errorf("%s", stream.Status().Error)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	start := time.Now()
	expectedEnd := start.Add(time.Duration(float64(len(samples)) / 8000 * float64(time.Second)))
	offset, voiced := 0, 0
	var first, last time.Time
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("translated speech timed out")
		case now := <-tick.C:
			frame := make([]int16, 160)
			if offset < len(samples) {
				copy(frame, samples[offset:])
				offset += 160
			}
			stream.Push(frame)
			output := stream.Take(160)
			audible := false
			for _, v := range output {
				if v > 200 || v < -200 {
					audible = true
					break
				}
			}
			if audible {
				voiced += 160
				last = now
				if first.IsZero() {
					first = now
				}
			}
			if stream.Status().State == "error" {
				return nil, fmt.Errorf("%s", stream.Status().Error)
			}
			if voiced >= 800 && now.After(expectedEnd) && now.Sub(last) > time.Second {
				stream.Close()
				for _, v := range stream.Take(160) {
					if v != 0 {
						return nil, fmt.Errorf("audio remained after close")
					}
				}
				return map[string]any{"target": target, "voiced_samples": voiced, "first_audio_after_input_end_seconds": first.Sub(expectedEnd).Seconds(), "close_cleared_audio": true}, nil
			}
		}
	}
}
func main() {
	english := flag.String("english", "", "synthetic English wave")
	chinese := flag.String("chinese", "", "synthetic Chinese wave")
	flag.Parse()
	if *english == "" || *chinese == "" {
		fmt.Fprintln(os.Stderr, "provide -english and -chinese 8 kHz PCM16 wave fixtures")
		os.Exit(2)
	}
	type result struct {
		value map[string]any
		err   error
	}
	results := make(chan result, 2)
	var work sync.WaitGroup
	for _, leg := range []struct{ path, target string }{{*english, "zh"}, {*chinese, "en"}} {
		work.Add(1)
		go func(path, target string) {
			defer work.Done()
			value, err := check(path, target)
			results <- result{value, err}
		}(leg.path, leg.target)
	}
	work.Wait()
	close(results)
	failed := false
	for r := range results {
		if r.err != nil {
			fmt.Fprintln(os.Stderr, r.err)
			failed = true
		} else {
			json.NewEncoder(os.Stdout).Encode(r.value)
		}
	}
	if failed {
		os.Exit(1)
	}
}
