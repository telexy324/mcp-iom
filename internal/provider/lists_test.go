package provider

import (
	"bank-ops-mcp/internal/config"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListForwarding(t *testing.T) {
	for _, kind := range []string{"cmdb_resources", "tickets", "alerts", "monitor_resources"} {
		t.Run(kind, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("apikey") != "server-key" {
					t.Error("authentication")
				}
				if r.URL.Query().Get("pageSize") != "9999" || len(r.URL.Query()["tags"]) != 2 {
					t.Error("query modified")
				}
				if kind == "cmdb_resources" || kind == "tickets" {
					var b map[string]any
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil || b["pageSize"] != float64(-1) {
						t.Error("body modified")
					}
				} else if r.Method != "GET" {
					t.Error("method")
				}
				w.Write([]byte(`{"total":99999,"custom":{"appKey":"returned-as-requested"},"large_id":9007199254740993}`))
			}))
			defer s.Close()
			c, _ := config.Load()
			c.BaseURL = s.URL
			c.APIKey = "server-key"
			c.MaxBody = 1048576
			out, e := NewHTTP(c).List(context.Background(), kind, ListQuery{Query: map[string][]string{"pageSize": {"9999"}, "tags": {"one", "two"}}, Body: map[string]any{"pageSize": -1}})
			if e != nil {
				t.Fatal(e)
			}
			raw, _ := json.Marshal(out.Data)
			if strings.Contains(string(raw), "returned-as-requested") || !strings.Contains(string(raw), "9007199254740993") || !strings.Contains(string(raw), "custom") {
				t.Fatalf("response invalid: %s", raw)
			}
		})
	}
}
func TestListEmptyParametersAndErrors(t *testing.T) {
	for _, status := range []int{200, 403} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(r.URL.Query()) != 1 {
				t.Error("injected filters")
			}
			w.WriteHeader(status)
			w.Write([]byte(`{"code":500,"message":"platform business error"}`))
		}))
		c, _ := config.Load()
		c.BaseURL = s.URL
		c.APIKey = "key"
		_, e := NewHTTP(c).List(context.Background(), "alerts", ListQuery{})
		s.Close()
		if (status == 200) != (e == nil) {
			t.Fatalf("status %d: %v", status, e)
		}
	}
}
