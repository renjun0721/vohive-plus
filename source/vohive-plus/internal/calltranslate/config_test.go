package calltranslate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPersistsPrivatelyAndNeverReturnsKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translation.json")
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.View().Enabled {
		t.Fatal("enabled by default")
	}
	c := Defaults()
	key := "fixture-only-secret"
	c.Enabled = true
	view, err := m.Update(Update{Config: c, APIKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), key) || strings.Contains(string(raw), "api_key") {
		t.Fatal("key leaked in response")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("unsafe mode", info.Mode())
	}
	loaded, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Snapshot().APIKey != key {
		t.Fatal("key not persisted")
	}
	if _, err = loaded.Update(Update{Config: c}); err != nil {
		t.Fatal(err)
	}
	if loaded.Snapshot().APIKey != key {
		t.Fatal("omitted key erased")
	}
	if _, err = loaded.Update(Update{Config: c, ClearKey: true}); err != nil {
		t.Fatal(err)
	}
	if loaded.View().Enabled || loaded.View().KeyConfigured {
		t.Fatal("clear did not disable and remove key")
	}
}
func TestConfigRejectsUnsafeOrIncompleteEndpoints(t *testing.T) {
	for _, endpoint := range []string{"http://api.example/a", "ws://api.example/a", "wss://user:pass@example/a", "wss://example/a?api_key=secret", "wss://example/a#fragment", "file:///tmp/key"} {
		c := Defaults()
		c.Endpoint = endpoint
		if Validate(c) == nil {
			t.Fatal("accepted", endpoint)
		}
	}
	c := Defaults()
	c.Enabled = true
	if Validate(c) == nil {
		t.Fatal("accepted cloud without key")
	}
	c.APIKey = "fixture"
	c.Incoming = false
	c.Outgoing = false
	if Validate(c) == nil {
		t.Fatal("no direction")
	}
	c.Incoming = true
	c.MaxMinutes = 61
	if Validate(c) == nil {
		t.Fatal("unbounded duration")
	}
	m, _ := NewManager(filepath.Join(t.TempDir(), "missing", "settings.json"))
	if m == nil {
		t.Fatal("manager missing")
	}
	if _, err := m.Update(Update{Config: Defaults()}); err == nil {
		t.Fatal("save failure ignored")
	}
	if m.Snapshot().Enabled {
		t.Fatal("failed save mutated config")
	}
}

// An optional feature's damaged settings must never prevent normal calls.
func TestDamagedSettingsDisableTranslationAndCanBeRepaired(t *testing.T) {
	for _, raw := range []string{`{"api_key":"fixture-sensitive",`, `{"enabled":true,"api_key":"fixture-sensitive","endpoint":"http://invalid"}`} {
		path := filepath.Join(t.TempDir(), "translation.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		m, err := NewManager(path)
		if err != nil || m == nil {
			t.Fatalf("optional configuration blocked startup: %v", err)
		}
		v := m.View()
		if v.Enabled || v.KeyConfigured || v.ConfigurationError == "" {
			t.Fatalf("unsafe fallback: %+v", v)
		}
		encoded, _ := json.Marshal(v)
		if strings.Contains(string(encoded), "fixture-sensitive") {
			t.Fatal("corrupt setting leaked")
		}
		if _, err = m.Update(Update{Config: Defaults()}); err != nil {
			t.Fatal(err)
		}
		if m.View().ConfigurationError != "" {
			t.Fatal("repair left stale error")
		}
	}
}
