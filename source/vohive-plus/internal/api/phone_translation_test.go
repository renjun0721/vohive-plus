package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yibaiba/hideck/internal/calltranslate"
	"github.com/yibaiba/hideck/internal/config"
	"github.com/yibaiba/hideck/internal/phone"
)

func TestTranslationRoutesRequireAuthAndNeverExposeAPIKey(t *testing.T) {
	service, err := phone.NewService(phone.ServiceOptions{Gateway: &phoneRouteGatewayStub{}, WebRTCUDPAddress: "127.0.0.1:0", TranslationConfigPath: filepath.Join(t.TempDir(), "translation.json")})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close(context.Background())
	server := &Server{auth: config.WebConfig{Username: "admin", Password: "secret"}, phone: service, shutdownCh: make(chan struct{})}
	router := gin.New()
	api := router.Group("/api")
	api.Use(server.authMiddleware())
	server.registerPhoneRoutes(api)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		r := performPhoneRequest(router, method, "/api/phone/translation", "", "", nil)
		if r.Code != http.StatusUnauthorized {
			t.Fatal("unauthenticated translation endpoint", method, r.Code)
		}
	}
	token := testSessionToken(t, "secret", time.Now().Add(time.Hour))
	if performPhoneRequest(router, http.MethodGet, "/api/phone/translation/local", "", "", nil).Code != http.StatusUnauthorized {
		t.Fatal("local status allowed without login")
	}
	cfg := calltranslate.Defaults()
	key := "fixture-private-translation-key"
	result := performPhoneRequest(router, http.MethodPut, "/api/phone/translation", token, "", calltranslate.Update{Config: cfg, APIKey: &key})
	if result.Code != http.StatusOK {
		t.Fatal(result.Code, result.Body.String())
	}
	get := performPhoneRequest(router, http.MethodGet, "/api/phone/translation", token, "", nil)
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), key) || strings.Contains(get.Body.String(), "api_key") {
		t.Fatal("credential leakage", get.Code)
	}
	var view phone.TranslationSettings
	if json.Unmarshal(get.Body.Bytes(), &view) != nil || !view.KeyConfigured || view.Enabled {
		t.Fatal("invalid defaults or key status")
	}
	cfg.Enabled = true
	bad := performPhoneRequest(router, http.MethodPut, "/api/phone/translation", token, "", calltranslate.Update{Config: cfg, ClearKey: true})
	if bad.Code != http.StatusOK {
		t.Fatal(bad.Code, bad.Body.String())
	}
	get = performPhoneRequest(router, http.MethodGet, "/api/phone/translation", token, "", nil)
	json.Unmarshal(get.Body.Bytes(), &view)
	if view.Enabled || view.KeyConfigured {
		t.Fatal("clear did not stop translation")
	}
	missing := performPhoneRequest(router, http.MethodPut, "/api/phone/translation", token, "", calltranslate.Update{Config: cfg})
	if missing.Code != http.StatusBadRequest {
		t.Fatal("enabled cloud without credentials", missing.Code)
	}
}
