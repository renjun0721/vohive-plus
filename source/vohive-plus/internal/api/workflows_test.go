package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/yibaiba/hideck/internal/config"
	"github.com/yibaiba/hideck/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkflowAuthenticatedCRUD(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workflow-api.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := database.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	service, err := workflow.Start(database, workflow.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := service.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	s := &Server{workflows: service, auth: config.WebConfig{Username: "admin", Password: "test-only-session-key"}}
	token, _, err := s.issueSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	group := router.Group("/api")
	group.Use(s.authMiddleware())
	s.registerWorkflowRoutes(group)
	request := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}
	body := `{"name":"手动测试","enabled":false,"trigger":{"kind":"manual"},"steps":[{"kind":"delay","seconds":1}]}`
	if r := request("POST", "/api/workflows", body, false); r.Code != 401 {
		t.Fatalf("unauthenticated write: %d", r.Code)
	}
	r := request("POST", "/api/workflows", body, true)
	if r.Code != 200 {
		t.Fatalf("create: %d %s", r.Code, r.Body.String())
	}
	var f workflow.Flow
	if err = json.Unmarshal(r.Body.Bytes(), &f); err != nil || f.ID == 0 {
		t.Fatalf("saved flow=%+v error=%v", f, err)
	}
	path := fmt.Sprintf("/api/workflows/%d", f.ID)
	if r = request("PUT", path, `{"name":"invalid","trigger":{"kind":"manual"},"steps":[]}`, true); r.Code != 400 {
		t.Fatalf("invalid accepted: %d", r.Code)
	}
	if r = request("GET", "/api/workflows", "", true); r.Code != 200 || !strings.Contains(r.Body.String(), "手动测试") {
		t.Fatalf("readback: %s", r.Body.String())
	}
	if r = request("POST", path+"/actions/run", "", true); r.Code != 202 {
		t.Fatalf("manual: %s", r.Body.String())
	}
	if r = request("GET", "/api/workflow-runs?flow_id=wrong", "", true); r.Code != 400 {
		t.Fatal("bad filter accepted")
	}
	if r = request("DELETE", path, "", true); r.Code != 200 {
		t.Fatalf("delete: %s", r.Body.String())
	}
	if r = request("POST", path+"/actions/run", "", true); r.Code != 404 {
		t.Fatalf("deleted flow can run: %d", r.Code)
	}
}
