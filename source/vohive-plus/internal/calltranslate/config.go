// Package calltranslate implements opt-in, server-side streaming interpretation.
package calltranslate

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const DefaultEndpoint = "wss://api.openai.com/v1/realtime/translations"
const DefaultModel = "gpt-realtime-translate"
const LocalEndpoint = "ws://127.0.0.1:18778/v1/realtime/translations"
const LocalModel = "vohive-local-opus-mt"

func (c Config) IsLocal() bool {
	u, err := url.Parse(c.Endpoint)
	if err != nil || c.Model != LocalModel || u.Scheme != "ws" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

type Config struct {
	Enabled    bool   `json:"enabled"`
	Incoming   bool   `json:"incoming"`
	Outgoing   bool   `json:"outgoing"`
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	MaxMinutes int    `json:"max_minutes"`
	APIKey     string `json:"-"`
}
type View struct {
	Config
	KeyConfigured      bool   `json:"key_configured"`
	ConfigurationError string `json:"configuration_error,omitempty"`
}
type Update struct {
	Config
	APIKey   *string `json:"api_key,omitempty"`
	ClearKey bool    `json:"clear_api_key,omitempty"`
}
type storedConfig struct {
	Config
	APIKey string `json:"api_key"`
}
type Manager struct {
	mu                 sync.RWMutex
	path               string
	cfg                Config
	configurationError string
}

func Defaults() Config {
	return Config{Incoming: true, Outgoing: true, Endpoint: DefaultEndpoint, Model: DefaultModel, MaxMinutes: 30}
}
func NewManager(path string) (*Manager, error) {
	m := &Manager{path: path, cfg: Defaults()}
	if path == "" {
		return m, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		m.configurationError = "翻译设置读取失败，已关闭翻译；请重新配置并保存"
		return m, nil
	}
	var disk storedConfig
	if json.Unmarshal(raw, &disk) != nil {
		m.configurationError = "翻译设置文件无效，已关闭翻译；请重新配置并保存"
		return m, nil
	}
	next := disk.Config
	next.APIKey = disk.APIKey
	if err = Validate(next); err != nil {
		m.configurationError = "翻译设置文件无效，已关闭翻译；请重新配置并保存"
		return m, nil
	}
	m.cfg = next
	return m, nil
}
func (m *Manager) Snapshot() Config { m.mu.RLock(); defer m.mu.RUnlock(); return m.cfg }
func (m *Manager) View() View {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c := m.cfg
	configured := c.APIKey != ""
	c.APIKey = ""
	return View{Config: c, KeyConfigured: configured, ConfigurationError: m.configurationError}
}
func Validate(c Config) error {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(c.Endpoint) > 2048 {
		return errors.New("翻译服务地址无效，请填写完整的 WebSocket 地址")
	}
	ip := net.ParseIP(u.Hostname())
	local := ip != nil && ip.IsLoopback()
	if u.Scheme != "wss" && !(u.Scheme == "ws" && local) {
		return errors.New("云端翻译必须使用 wss:// 安全连接")
	}
	if len(c.Model) == 0 || len(c.Model) > 128 || strings.ContainsAny(c.Model, "\r\n") {
		return errors.New("请填写有效的翻译模型名称")
	}
	if c.MaxMinutes < 1 || c.MaxMinutes > 60 {
		return errors.New("单次翻译时长必须为 1–60 分钟")
	}
	if len(c.APIKey) > 8192 || strings.ContainsAny(c.APIKey, "\r\n") {
		return errors.New("API 密钥格式无效")
	}
	if c.Enabled && (!c.Incoming && !c.Outgoing) {
		return errors.New("请至少开启一个翻译方向")
	}
	if c.Enabled && c.APIKey == "" && !local {
		return errors.New("请先在系统设置中配置翻译 API 密钥")
	}
	return nil
}
func (m *Manager) Update(u Update) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := u.Config
	next.Endpoint = strings.TrimSpace(next.Endpoint)
	next.Model = strings.TrimSpace(next.Model)
	next.APIKey = m.cfg.APIKey
	if u.APIKey != nil && strings.TrimSpace(*u.APIKey) != "" {
		next.APIKey = strings.TrimSpace(*u.APIKey)
	}
	if u.ClearKey {
		next.APIKey = ""
		next.Enabled = false
	}
	if err := Validate(next); err != nil {
		return View{}, err
	}
	if m.path != "" {
		raw, err := json.MarshalIndent(storedConfig{Config: next, APIKey: next.APIKey}, "", "  ")
		if err != nil {
			return View{}, err
		}
		f, err := os.CreateTemp(filepath.Dir(m.path), ".call-translation-*")
		if err != nil {
			return View{}, err
		}
		name := f.Name()
		defer os.Remove(name)
		if err = f.Chmod(0600); err == nil {
			_, err = f.Write(append(raw, '\n'))
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(name, m.path)
		}
		if err != nil {
			return View{}, errors.New("翻译设置保存失败，请检查配置目录权限")
		}
	}
	m.cfg = next
	m.configurationError = ""
	configured := next.APIKey != ""
	next.APIKey = ""
	return View{Config: next, KeyConfigured: configured}, nil
}
