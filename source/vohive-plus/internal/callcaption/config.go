// Package callcaption observes original call audio without replacing it.
package callcaption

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

const LocalEndpoint = "ws://127.0.0.1:18778/v1/captions"

type Profile struct {
	ASREndpoint              string `json:"asr_endpoint"`
	ASRModel                 string `json:"asr_model"`
	TranslationEndpoint      string `json:"translation_endpoint"`
	TranslationModel         string `json:"translation_model"`
	AppID                    string `json:"app_id,omitempty"`
	ResourceID               string `json:"resource_id,omitempty"`
	ASRKey                   string `json:"asr_key,omitempty"`
	TranslationKey           string `json:"translation_key,omitempty"`
	ASRKeyConfigured         bool   `json:"asr_key_configured,omitempty"`
	TranslationKeyConfigured bool   `json:"translation_key_configured,omitempty"`
}
type Config struct {
	Enabled  bool               `json:"enabled"`
	Provider string             `json:"provider"`
	Profiles map[string]Profile `json:"profiles"`
}
type Update struct {
	Config
	ClearKeys bool `json:"clear_keys"`
}
type Settings struct {
	Config
	ConfigurationError string `json:"configuration_error,omitempty"`
}
type Manager struct {
	mu      sync.RWMutex
	path    string
	cfg     Config
	problem string
}

func Defaults() Config {
	return Config{Provider: "local", Profiles: map[string]Profile{
		"qwen":   {ASREndpoint: "wss://dashscope.aliyuncs.com/api-ws/v1/inference", ASRModel: "fun-asr-realtime", TranslationEndpoint: "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions", TranslationModel: "qwen-mt-flash"},
		"doubao": {ASREndpoint: "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_async", ASRModel: "bigmodel", ResourceID: "volc.seedasr.sauc.duration", TranslationEndpoint: "https://ark.cn-beijing.volces.com/api/v3/chat/completions", TranslationModel: "doubao-seed-2-1-lite-260915"},
	}}
}
func clone(c Config) Config {
	n := c
	n.Profiles = map[string]Profile{}
	for k, v := range c.Profiles {
		n.Profiles[k] = v
	}
	return n
}
func NewManager(path string) *Manager {
	m := &Manager{path: path, cfg: Defaults()}
	if path == "" {
		return m
	}
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return m
	}
	var c Config
	if e != nil || json.Unmarshal(b, &c) != nil || validate(c) != nil {
		m.problem = "字幕设置读取失败，已关闭；请重新保存"
		return m
	}
	m.cfg = c
	return m
}
func (m *Manager) Snapshot() Config { m.mu.RLock(); defer m.mu.RUnlock(); return clone(m.cfg) }
func (m *Manager) View() Settings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c := clone(m.cfg)
	for k, p := range c.Profiles {
		p.ASRKeyConfigured = p.ASRKey != ""
		p.TranslationKeyConfigured = p.TranslationKey != ""
		p.ASRKey = ""
		p.TranslationKey = ""
		c.Profiles[k] = p
	}
	return Settings{c, m.problem}
}
func validURL(raw, scheme string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 2048 {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == scheme || (ip != nil && ip.IsLoopback() && u.Scheme == strings.TrimSuffix(scheme, "s"))
}
func validate(c Config) error {
	if c.Provider != "local" && c.Provider != "qwen" && c.Provider != "doubao" {
		return errors.New("请选择本机、千问或豆包")
	}
	for _, name := range []string{"qwen", "doubao"} {
		p, ok := c.Profiles[name]
		if !ok || !validURL(p.ASREndpoint, "wss") || !validURL(p.TranslationEndpoint, "https") {
			return errors.New("请填写有效的安全服务地址")
		}
		for _, s := range []string{p.ASRKey, p.TranslationKey, p.AppID, p.ResourceID, p.ASRModel, p.TranslationModel} {
			if len(s) > 8192 || strings.ContainsAny(s, "\r\n") {
				return errors.New("字幕服务配置格式无效")
			}
		}
		if p.ASRModel == "" || p.TranslationModel == "" {
			return errors.New("请填写识别和翻译模型")
		}
	}
	if c.Enabled && c.Provider != "local" {
		p := c.Profiles[c.Provider]
		if p.ASRKey == "" || p.TranslationKey == "" {
			return errors.New("请先配置语音识别和文字翻译密钥")
		}
		if c.Provider == "doubao" && p.ResourceID == "" {
			return errors.New("请填写豆包语音资源 ID")
		}
	}
	return nil
}
func (m *Manager) Update(u Update) (Settings, error) {
	m.mu.Lock()
	n := clone(u.Config)
	if n.Profiles == nil {
		n.Profiles = map[string]Profile{}
	}
	for _, k := range []string{"qwen", "doubao"} {
		p, ok := n.Profiles[k]
		old := m.cfg.Profiles[k]
		if !ok {
			p = old
		}
		if p.ASRKey == "" {
			p.ASRKey = old.ASRKey
		}
		if p.TranslationKey == "" {
			p.TranslationKey = old.TranslationKey
		}
		if u.ClearKeys && k == n.Provider {
			p.ASRKey = ""
			p.TranslationKey = ""
			n.Enabled = false
		}
		p.ASRKeyConfigured = false
		p.TranslationKeyConfigured = false
		n.Profiles[k] = p
	}
	if e := validate(n); e != nil {
		m.mu.Unlock()
		return Settings{}, e
	}
	if m.path != "" {
		b, e := json.Marshal(n)
		if e == nil {
			var f *os.File
			f, e = os.CreateTemp(filepath.Dir(m.path), ".call-captions-*")
			if e == nil {
				tmp := f.Name()
				e = f.Chmod(0600)
				if e == nil {
					_, e = f.Write(b)
				}
				if e == nil {
					e = f.Sync()
				}
				ce := f.Close()
				if e == nil {
					e = ce
				}
				if e == nil {
					e = os.Rename(tmp, m.path)
				}
				os.Remove(tmp)
			}
		}
		if e != nil {
			m.mu.Unlock()
			return Settings{}, errors.New("字幕设置保存失败")
		}
	}
	m.cfg = n
	m.problem = ""
	m.mu.Unlock()
	return m.View(), nil
}
