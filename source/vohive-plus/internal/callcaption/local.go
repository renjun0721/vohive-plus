package callcaption

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type LocalReadiness struct {
	Ready   bool   `json:"ready"`
	Message string `json:"message"`
}

func LocalStatus(ctx context.Context) LocalReadiness {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:18778/health", nil)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := client.Do(req)
	if e == nil {
		defer r.Body.Close()
		var d struct{ Ready, Captions bool }
		if r.StatusCode == 200 && json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&d) == nil && d.Ready && d.Captions {
			return LocalReadiness{true, "本机实时字幕服务已就绪"}
		}
	}
	return LocalReadiness{false, "本机字幕服务未就绪，请先启动或更新本机服务"}
}
