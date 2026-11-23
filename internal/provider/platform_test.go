package provider

import (
	"bank-ops-mcp/internal/config"
	"bank-ops-mcp/internal/model"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCMDBContract(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "test-secret" {
			t.Error("missing apikey")
		}
		switch r.URL.Path {
		case "/store/openapi/v2/resources/get":
			if r.Method != "GET" || r.URL.Query().Get("id") != "SYS001" {
				t.Error("resource request")
			}
			w.Write([]byte(`{"id":"SYS001","name":"Example","classCode":"BusinessSystem"}`))
		case "/store/openapi/v2/resources/query_related":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if r.Method != "POST" || r.URL.Query().Get("resource_id") != "SYS001" || r.URL.Query().Get("relation_type_code") != "Contains" || body["pageNum"] != float64(0) || body["needCount"] != true {
				t.Error("related request")
			}
			w.Write([]byte(`{"totalRecords":1,"dataList":[{"id":"CI001","name":"app01","classCode":"CustomServer"}]}`))
		case "/store/openapi/v2/relations/query":
			if r.URL.Query().Get("src_id") == "SYS001" {
				w.Write([]byte(`{"totalRecords":1,"dataList":[{"srcId":"SYS001","dstId":"CI001","typeCode":"Contains","state":"APPLY"}]}`))
			} else {
				w.Write([]byte(`{"totalRecords":0,"dataList":[]}`))
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer s.Close()
	c, _ := config.Load()
	c.BaseURL = s.URL
	c.APIKey = "test-secret"
	c.RelationType = "Contains"
	out, e := NewHTTP(c).GetSystemInfo(context.Background(), "SYS001")
	if e != nil || len(out.Components) != 1 || len(out.Dependencies) != 1 || out.Components[0].Type != "unrecognized:CustomServer" || out.Meta.Truncated {
		t.Fatalf("%+v %v", out, e)
	}
}

func TestITSMContract(t *testing.T) {
	for _, scenario := range []string{"success", "wrong_ci", "scan_limit", "bad_time", "missing_system", "bad_json"} {
		t.Run(scenario, func(t *testing.T) {
			pages := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("apikey") != "test-secret" || r.URL.Query().Get("appkey") != "test-app" {
					t.Error("authentication")
				}
				switch r.URL.Path {
				case "/itsm/openapi/v3/tickets/query":
					pages++
					var body map[string]any
					json.NewDecoder(r.Body).Decode(&body)
					if r.Method != "POST" || body["page_index"] != float64(pages) || body["page_size"] != float64(1) || body["start_time"] != nil || body["update_start_time"] != nil {
						t.Error("pagination/time request")
					}
					if scenario == "bad_json" {
						w.Write([]byte(`{"error":"failure"}`))
						return
					}
					if pages == 1 {
						w.Write([]byte(`{"counts":2,"ticket_list":[{"id":"T1","number":"CHG1","title":"Example","model_id":"M1","status":3}]}`))
					} else {
						w.Write([]byte(`{"counts":2,"ticket_list":[{"id":"T2","model_id":"M1"}]}`))
					}
				case "/itsm/openapi/v3/tickets/queryTicketFormById":
					if r.URL.Query().Get("ticketId") == "T2" {
						w.Write([]byte(`{"formData":{"system":"SYS002"}}`))
						return
					}
					switch scenario {
					case "bad_time":
						w.Write([]byte(`{"formData":{"system":"SYS001","actual_start":"not-a-time","actual_end":"2026-11-13T13:45:00+08:00"}}`))
					case "missing_system":
						w.Write([]byte(`{"formData":{}}`))
					default:
						w.Write([]byte(`{"formData":{"system":"SYS001","actual_start":"2026-11-13T13:30:00+08:00","actual_end":"2026-11-13T13:45:00+08:00"}}`))
					}
				case "/itsm/openapi/v3/tickets/getResRelation":
					if r.URL.Query().Get("ticket_id") != "T1" {
						t.Error("ticket parameter")
					}
					w.Write([]byte(`[[{"ticket_id":"T1"},{"res_id":"CI001"}]]`))
				default:
					t.Errorf("unexpected endpoint %s", r.URL.Path)
				}
			}))
			defer s.Close()
			c, _ := config.Load()
			c.BaseURL = s.URL
			c.APIKey = "test-secret"
			c.AppKey = "test-app"
			c.SystemField = "system"
			c.StartField = "actual_start"
			c.EndField = "actual_end"
			c.Models = map[string]string{"M1": "change"}
			c.MaxResults = 1
			if scenario == "scan_limit" {
				c.MaxPages = 1
			}
			q := model.Query{SystemID: "SYS001", Start: "2026-11-13T13:00:00+08:00", End: "2026-11-13T15:00:00+08:00", Limit: 1, CIIDs: []string{"CI001"}}
			if scenario == "wrong_ci" {
				q.CIIDs = []string{"CI002"}
			}
			out, e := NewHTTP(c).SearchChanges(context.Background(), q)
			if scenario == "success" {
				if e != nil || len(out.Changes) != 1 || out.Changes[0].Status != "unknown" || out.Changes[0].ID != "CHG1" || pages != 2 || *out.Meta.TotalCount != 1 {
					t.Fatalf("%+v %v pages=%d", out, e, pages)
				}
			} else if scenario == "wrong_ci" {
				if e != nil || len(out.Changes) != 0 {
					t.Fatalf("%+v %v", out, e)
				}
			} else if e == nil || strings.Contains(e.Error(), "test-secret") {
				t.Fatalf("expected safe error: %v", e)
			}
		})
	}
}
