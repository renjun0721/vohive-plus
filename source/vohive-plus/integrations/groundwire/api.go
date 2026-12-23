package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The existing local API authenticates short-lived HMAC bearer sessions. The
// signing material lives only in the root-owned runtime configuration.
type API struct {
	base, secret string
	localMedia   string
	client       *http.Client
}
type APIError struct{ Status int }

func (e APIError) Error() string { return fmt.Sprintf("VoHive HTTP %d", e.Status) }
func (a *API) request(ctx context.Context, method, path, lease string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		reader = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, a.base+"/api"+path, reader)
	if e != nil {
		return nil, e
	}
	expiry := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	h := hmac.New(sha256.New, []byte(a.secret))
	h.Write([]byte(expiry))
	req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString([]byte(expiry+"."+hex.EncodeToString(h.Sum(nil)))))
	req.Header.Set("Content-Type", "application/json")
	if lease != "" {
		req.Header.Set("X-Phone-Lease", lease)
	}
	res, e := a.client.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()
		return nil, APIError{res.StatusCode}
	}
	return res, nil
}
func (a *API) call(ctx context.Context, method, path, lease string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	res, e := a.request(ctx, method, path, lease, body)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if out == nil {
		_, e = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
		return e
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

type CallView struct {
	CallID    string `json:"call_id"`
	DeviceID  string `json:"device_id"`
	Direction string `json:"direction"`
	Peer      string `json:"peer"`
	Status    string `json:"status"`
	EndReason string `json:"end_reason"`
}
type PhoneEvent struct {
	ID   uint64   `json:"id"`
	Type string   `json:"type"`
	Call CallView `json:"call"`
}

func (a *API) events(ctx context.Context, emit func(PhoneEvent)) error {
	// Every reconnect is reconciled against active calls by Bridge.reconcile;
	// never replay historical incoming events as a new dial operation.
	res, e := a.request(ctx, "GET", "/phone/events", "", nil)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event PhoneEvent
		if json.Unmarshal([]byte(line[6:]), &event) == nil {
			emit(event)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanner.Err() != nil {
		return scanner.Err()
	}
	return io.EOF
}
