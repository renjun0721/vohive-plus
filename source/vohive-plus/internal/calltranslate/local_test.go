package calltranslate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalHealthRequiresOfflineModelIdentity(t *testing.T) {
	for _, body := range []struct {
		raw   string
		ready bool
	}{
		{`{"ready":true,"offline":true,"model":"vohive-local-opus-mt"}`, true},
		{`{"ready":true,"offline":false,"model":"vohive-local-opus-mt"}`, false},
		{`{"ready":true,"offline":true,"model":"other"}`, false},
		{`not JSON`, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body.raw)) }))
		got := readLocalStatus(context.Background(), server.Client(), server.URL)
		server.Close()
		if got.Ready != body.ready {
			t.Fatalf("incorrect readiness for %s", body.raw)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if readLocalStatus(ctx, &http.Client{}, "http://127.0.0.1:1").Ready {
		t.Fatal("cancelled check ready")
	}
}
