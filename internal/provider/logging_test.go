package provider

import (
	"bank-ops-mcp/internal/config"
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestUpstreamLogging(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		level  slog.Level
		status int
	}{{"off", slog.LevelDebug, 200}, {"body", slog.LevelInfo, 200}, {"summary", slog.LevelDebug, 200}, {"body", slog.LevelDebug, 200}, {"body", slog.LevelDebug, 403}} {
		t.Run(tc.mode+tc.level.String()+http.StatusText(tc.status), func(t *testing.T) {
			var logs bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: tc.level})))
			defer slog.SetDefault(old)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("apikey") != "test-api-key" {
					t.Error("logging changed request")
				}
				w.WriteHeader(tc.status)
				w.Write([]byte(`{"records":[{"name":"visible-result","appKey":"unconfigured-secret","headers":{"X-Auth":"hidden"},"description":"test-api-key user@example.com"}]}`))
			}))
			defer srv.Close()
			c, _ := config.Load()
			c.BaseURL = srv.URL
			c.APIKey = "test-api-key"
			c.UpstreamLog = tc.mode
			h := NewHTTP(c)
			b, e := h.request(context.Background(), "POST", "/test", url.Values{"filter": {"visible-filter"}}, map[string]any{"password": "hidden-password", "name": "visible-request"})
			if tc.status == 200 && (e != nil || !bytes.Contains(b, []byte("unconfigured-secret"))) {
				t.Fatal("response changed")
			}
			if tc.status == 403 && (e == nil || !strings.Contains(e.Error(), "permission_denied")) {
				t.Fatal("status changed")
			}
			output := logs.String()
			if tc.mode == "off" || tc.level == slog.LevelInfo {
				if output != "" {
					t.Fatal("logging not disabled")
				}
				return
			}
			for _, secret := range []string{"test-api-key", "unconfigured-secret", "hidden-password", "user@example.com"} {
				if strings.Contains(output, secret) {
					t.Fatal("secret leaked")
				}
			}
			if !strings.Contains(output, "upstream_request_id") || !strings.Contains(output, "upstream_response") {
				t.Fatal("missing summary")
			}
			if tc.mode == "body" {
				if !strings.Contains(output, "visible-result") || !strings.Contains(output, "visible-request") || !strings.Contains(output, "visible-filter") {
					t.Fatal("missing body")
				}
			} else if strings.Contains(output, "visible-") {
				t.Fatal("summary includes body")
			}
		})
	}
}
func TestLogBodyLimits(t *testing.T) {
	c, _ := config.Load()
	c.LogBodyLimit = 30
	h := NewHTTP(c)
	if got := h.logBody([]byte(`{"name":"` + strings.Repeat("中", 100) + `","token":"topsecret"}`)); !strings.Contains(got, "TRUNCATED") || strings.Contains(got, "topsecret") {
		t.Fatal(got)
	}
	if got := h.logBody([]byte("Authorization: Bearer unknown-secret")); strings.Contains(got, "unknown-secret") || !strings.Contains(got, "OMITTED") {
		t.Fatal(got)
	}
}

func TestApplicationKeyResponseNotLogged(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`"dynamic-application-key"`)) }))
	defer srv.Close()
	c, _ := config.Load()
	c.BaseURL = srv.URL
	c.UpstreamLog = "body"
	key, e := NewHTTP(c).applicationKey(context.Background(), "example")
	if e != nil || key != "dynamic-application-key" {
		t.Fatal(e)
	}
	if strings.Contains(logs.String(), key) {
		t.Fatal("application credential leaked")
	}
}
