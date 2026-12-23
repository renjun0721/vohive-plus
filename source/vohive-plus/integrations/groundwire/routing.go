package main

import (
	"errors"
	"regexp"
	"sort"
	"strings"
)

type DialRoute struct {
	DeviceID string `json:"device_id"`
	Label    string `json:"label"`
}

var routeKey = regexp.MustCompile(`^[1-9][0-9]?$`)

func validateDialRoutes(a Account) error {
	for key, r := range a.DialRoutes {
		if !routeKey.MatchString(key) || r.DeviceID == "" || strings.ContainsAny(r.Label, "\r\n") {
			return errors.New("invalid SIP dial route")
		}
	}
	return nil
}

// Keep digest verification against the original SIP URI. Only after auth do
// we strip an explicit *N* prefix from the number sent to the carrier.
// Unknown/malformed prefixes fail closed; never silently dial on another SIM.
func (a Account) selectOutbound(dialed string) (Account, string, error) {
	if strings.HasPrefix(dialed, "*") {
		parts := strings.SplitN(dialed[1:], "*", 2)
		if len(parts) != 2 || !routeKey.MatchString(parts[0]) || !number.MatchString(parts[1]) {
			return Account{}, "", errors.New("invalid dial selection")
		}
		r, ok := a.DialRoutes[parts[0]]
		if !ok || r.DeviceID == "" {
			return Account{}, "", errors.New("unknown dial selection")
		}
		a.DeviceID, a.Label = r.DeviceID, r.Label
		return a, parts[1], nil
	}
	if !number.MatchString(dialed) {
		return Account{}, "", errors.New("invalid number")
	}
	return a, dialed, nil
}

func (a Account) acceptsIncoming(device string) bool {
	return device != "" && (a.AllDevices || a.DeviceID == device)
}

func (a Account) forDevice(device string) Account {
	label := device
	if a.DeviceID == device {
		label = a.Label
	}
	a.DeviceID, a.Label = device, label
	keys := make([]string, 0, len(a.DialRoutes))
	for k := range a.DialRoutes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := a.DialRoutes[k]
		if r.DeviceID == device && r.Label != "" {
			a.Label = r.Label
			break
		}
	}
	return a
}

// Caller holds b.mu; stable ordering avoids map iteration selecting a random
// registered account when both a dedicated and a catch-all account exist.
func (b *Bridge) incomingAccountOrder(device string) []string {
	keys := make([]string, 0, len(b.accounts))
	for k := range b.accounts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, c := b.accounts[keys[i]], b.accounts[keys[j]]
		x, y := a.DeviceID == device, c.DeviceID == device
		if x != y {
			return x
		}
		return keys[i] < keys[j]
	})
	return keys
}
