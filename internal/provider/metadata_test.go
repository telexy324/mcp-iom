package provider

import (
	"bank-ops-mcp/internal/config"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMetadata(t *testing.T) {
	for _, kind := range []string{"cmdb_relation_types", "cmdb_attributes", "itsm_fields"} {
		t.Run(kind, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Query().Get("apikey") != "secret" {
					t.Error("request authentication/method")
				}
				switch kind {
				case "cmdb_attributes":
					if r.URL.Path != "/store/openapi/v2/models/attrs/get_by_class" || r.URL.Query().Get("class_code") != "Server" {
						t.Error("attribute request")
					}
				case "cmdb_relation_types":
					if r.URL.Path != "/store/openapi/v2/models/relations/types/get_all" {
						t.Error("relation request")
					}
				case "itsm_fields":
					if r.URL.Path != "/itsm/openapi/v3/field/query" || r.URL.Query().Get("keyword") != "时间" {
						t.Error("field request")
					}
				}
				rows := `[{"id":"1","code":"one","name":"secret","headers":{"Authorization":"private"}},{"id":"2","code":"two","name":"Two"}]`
				if kind == "itsm_fields" {
					rows = `{"counts":"2,","field_list":` + rows + `}`
				}
				w.Write([]byte(rows))
			}))
			defer s.Close()
			c, _ := config.Load()
			c.BaseURL = s.URL
			c.APIKey = "secret"
			c.MaxResults = 1
			filter := ""
			if kind == "cmdb_attributes" {
				filter = "Server"
			}
			if kind == "itsm_fields" {
				filter = "时间"
			}
			out, e := NewHTTP(c).QueryMetadata(context.Background(), kind, filter)
			if e != nil || len(out.Items) != 1 || !out.Meta.Truncated || *out.Meta.TotalCount != 2 || out.Items[0].Name != "[REDACTED]" {
				t.Fatalf("%+v %v", out, e)
			}
		})
	}
}
func TestMetadataRejectsUnknown(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"error":"failed"}`)) }))
	defer s.Close()
	c, _ := config.Load()
	c.BaseURL = s.URL
	h := NewHTTP(c)
	for _, kind := range []string{"cmdb_relation_types", "itsm_fields", "delete"} {
		if _, e := h.QueryMetadata(context.Background(), kind, ""); e == nil {
			t.Fatal("accepted unknown response/query")
		}
	}
	if _, e := h.QueryMetadata(context.Background(), "cmdb_attributes", ""); e == nil {
		t.Fatal("empty class")
	}
}
