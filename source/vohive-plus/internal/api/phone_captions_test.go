package api

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/yibaiba/hideck/internal/callcaption"
	"github.com/yibaiba/hideck/internal/calltranslate"
	"github.com/yibaiba/hideck/internal/config"
	"github.com/yibaiba/hideck/internal/phone"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCaptionAPIsRequireAuthenticationAndDisableVoiceConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service, e := phone.NewService(phone.ServiceOptions{Gateway: &phoneRouteGatewayStub{}, WebRTCUDPAddress: "127.0.0.1:0", CaptionConfigPath: filepath.Join(t.TempDir(), "captions.json")})
	if e != nil {
		t.Fatal(e)
	}
	defer service.Close(context.Background())
	server := &Server{auth: config.WebConfig{Username: "admin", Password: "fixture"}, phone: service, shutdownCh: make(chan struct{})}
	router := gin.New()
	group := router.Group("/api")
	group.Use(server.authMiddleware())
	server.registerPhoneRoutes(group)
	for _, path := range []string{"/api/phone/captions", "/api/phone/captions/local", "/api/phone/captions/transcript"} {
		if got := performPhoneRequest(router, http.MethodGet, path, "", "", nil).Code; got != http.StatusUnauthorized {
			t.Fatalf("unauthenticated read %s: %d", path, got)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		path := "/api/phone/captions"
		if method == http.MethodDelete {
			path += "/transcript"
		}
		if got := performPhoneRequest(router, method, path, "", "", nil).Code; got != http.StatusUnauthorized {
			t.Fatal("unauthenticated mutation", got)
		}
	}
	token := testSessionToken(t, "fixture", time.Now().Add(time.Hour))
	cfg := callcaption.Defaults()
	p := cfg.Profiles["qwen"]
	p.ASRKey = "fixture-private-asr"
	p.TranslationKey = "fixture-private-mt"
	cfg.Profiles["qwen"] = p
	response := performPhoneRequest(router, http.MethodPut, "/api/phone/captions", token, "", callcaption.Update{Config: cfg})
	if response.Code != 200 || strings.Contains(response.Body.String(), "fixture-private") {
		t.Fatal("secret returned or save failed", response.Code)
	}
	voice := calltranslate.Defaults()
	voice.Enabled = true
	voice.Endpoint = "ws://127.0.0.1:18778/v1/realtime/translations"
	if _, e := service.UpdateTranslation(calltranslate.Update{Config: voice}); e != nil {
		t.Fatal(e)
	}
	cfg.Enabled = true
	if response = performPhoneRequest(router, http.MethodPut, "/api/phone/captions", token, "", callcaption.Update{Config: cfg}); response.Code != 400 {
		t.Fatal("simultaneous voice and captions enabled")
	}
	voice.Enabled = false
	service.UpdateTranslation(calltranslate.Update{Config: voice})
	if response = performPhoneRequest(router, http.MethodPut, "/api/phone/captions", token, "", callcaption.Update{Config: cfg}); response.Code != 200 {
		t.Fatal("caption enable failed")
	}
	voice.Enabled = true
	if _, e = service.UpdateTranslation(calltranslate.Update{Config: voice}); e == nil {
		t.Fatal("voice enabled while captions active")
	}
	if response = performPhoneRequest(router, http.MethodDelete, "/api/phone/captions/transcript", token, "", nil); response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("clear/cache control failed")
	}
}
