package provider

import (
	"bank-ops-mcp/internal/config"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

var upstreamSequence atomic.Uint64

type HTTP struct {
	c      config.Config
	client *http.Client
}

func NewHTTP(c config.Config) *HTTP {
	return &HTTP{c, &http.Client{Timeout: time.Duration(c.Timeout) * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (h *HTTP) request(ctx context.Context, method, path string, v url.Values, body any) (result []byte, requestErr error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("upstream_configuration_error")
	}
	u, e := url.Parse(strings.TrimRight(h.c.BaseURL, "/") + path)
	if e != nil {
		return nil, fmt.Errorf("upstream_configuration_error")
	}
	if v == nil {
		v = url.Values{}
	}
	if h.c.APIKey != "" {
		v.Set("apikey", h.c.APIKey)
	}
	if strings.HasPrefix(path, "/itsm/") && h.c.AppKey != "" {
		v.Set("appkey", h.c.AppKey)
	}
	u.RawQuery = v.Encode()
	var data []byte
	if body != nil {
		data, e = json.Marshal(body)
		if e != nil {
			return nil, fmt.Errorf("upstream_configuration_error")
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
	if e != nil {
		return nil, fmt.Errorf("upstream_configuration_error")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if h.c.HeaderName != "" {
		req.Header.Set(h.c.HeaderName, h.c.HeaderValue)
	}
	start := time.Now()
	logEnabled := h.c.UpstreamLog != "off" && h.c.UpstreamLog != "" && slog.Default().Enabled(ctx, slog.LevelDebug)
	status := 0
	var responseBody []byte
	if logEnabled {
		requestID := upstreamSequence.Add(1)
		attrs := []any{"upstream_request_id", requestID, "method", method, "host", h.logText(u.Host), "path", h.logText(path)}
		requestAttrs := append([]any{}, attrs...)
		if h.c.UpstreamLog == "body" {
			query := map[string]any{}
			for key, values := range v {
				query[key] = values
			}
			raw, _ := json.Marshal(query)
			requestAttrs = append(requestAttrs, "query", h.logBody(raw), "request_body", h.logBody(data))
		}
		slog.DebugContext(ctx, "upstream_request", requestAttrs...)
		defer func() {
			responseAttrs := append([]any{}, attrs...)
			responseAttrs = append(responseAttrs, "status", status, "duration_ms", time.Since(start).Milliseconds(), "success", requestErr == nil)
			if requestErr != nil {
				responseAttrs = append(responseAttrs, "error", requestErr.Error())
			}
			if h.c.UpstreamLog == "body" {
				if path == "/alert/openapi/v2/application/queryByName" {
					responseAttrs = append(responseAttrs, "response_body", "[REDACTED: application key]")
				} else {
					responseAttrs = append(responseAttrs, "response_body", h.logBody(responseBody))
				}
			}
			slog.DebugContext(ctx, "upstream_response", responseAttrs...)
		}()
	}
	res, e := h.client.Do(req)
	if e != nil {
		if errors.Is(e, context.DeadlineExceeded) {
			return nil, fmt.Errorf("upstream_timeout")
		}
		return nil, fmt.Errorf("upstream_connection_error")
	}
	defer res.Body.Close()
	status = res.StatusCode
	if logEnabled && h.c.UpstreamLog == "body" && res.StatusCode != 200 {
		responseBody, _ = io.ReadAll(io.LimitReader(res.Body, int64(h.c.MaxBody)+1))
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, fmt.Errorf("upstream_permission_denied")
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("upstream_status_%d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, int64(h.c.MaxBody)+1))
	responseBody = b
	if e != nil {
		return nil, fmt.Errorf("upstream_read_error")
	}
	if len(b) > h.c.MaxBody {
		return nil, fmt.Errorf("upstream_response_too_large")
	}
	return b, nil
}
