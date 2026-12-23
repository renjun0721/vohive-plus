package calltranslate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type LocalServiceStatus struct {
	Ready   bool   `json:"ready"`
	Message string `json:"message"`
}

// The target is fixed server-side, never supplied by a browser or global proxy.
func LocalStatus(ctx context.Context) LocalServiceStatus {
	client := &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	return readLocalStatus(ctx, client, "http://127.0.0.1:18778/health")
}
func readLocalStatus(ctx context.Context, client *http.Client, endpoint string) LocalServiceStatus {
	unavailable := LocalServiceStatus{Message: "本机离线翻译服务未就绪，请先启动模型服务"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return unavailable
	}
	response, err := client.Do(req)
	if err != nil {
		return unavailable
	}
	defer response.Body.Close()
	var status struct {
		Ready   bool   `json:"ready"`
		Offline bool   `json:"offline"`
		Model   string `json:"model"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&status) != nil || !status.Ready || !status.Offline || status.Model != LocalModel {
		return unavailable
	}
	return LocalServiceStatus{Ready: true, Message: "本机离线翻译服务已就绪"}
}
