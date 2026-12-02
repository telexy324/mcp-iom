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

func monitoringServer(t *testing.T, fn http.HandlerFunc) (*HTTP, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "synthetic-key" {
			t.Error("missing API key")
		}
		switch r.URL.Path {
		case "/store/openapi/v2/resources/get":
			w.Write([]byte(`{"id":"SYS001","classCode":"BusinessSystem"}`))
		case "/store/openapi/v2/resources/query_related":
			if r.Method != "POST" || r.URL.Query().Get("resource_id") != "SYS001" || r.URL.Query().Get("relation_type_code") != "Contains" {
				t.Error("scope query")
			}
			w.Write([]byte(`{"totalRecords":1,"dataList":[{"id":"CI001"}]}`))
		default:
			fn(w, r)
		}
	}))
	c, _ := config.Load()
	c.BaseURL = srv.URL
	c.APIKey = "synthetic-key"
	c.RelationType = "Contains"
	c.AlertListPath = "/data/items"
	c.AlertTotalPath = "/data/total"
	c.MaxResults = 2
	c.MaxPages = 5
	return NewHTTP(c), srv.Close
}
func alertQuery() model.Query {
	return model.Query{SystemID: "SYS001", Start: "2026-11-13T13:00:00+08:00", End: "2026-11-13T15:00:00+08:00", Limit: 1}
}

const alertOne = `{"id":"A1","resObjectId":"CI001","name":"Example","severity":"3","firstOccurTime":1794547800000,"lastOccurTime":1794547860000,"count":12,"description":"Example incident"}`
const alertTwo = `{"id":"A2","resObjectId":"CI001","name":"Example 2","severity":2,"firstOccurTime":1794549600000,"lastOccurTime":1794549660000,"count":1}`

func TestAlertsContract(t *testing.T) {
	h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/alert/openapi/v2/incident/query" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		v := r.URL.Query()
		if v.Get("resObjectId") != "CI001" || v.Get("pageNo") != "1" || v.Get("pageSize") != "2" || v.Get("firstBegin") != "1794546000000" || v.Get("firstEnd") != "1794553200000" {
			t.Errorf("query parameters %v", v)
		}
		w.Write([]byte(`{"code":200,"data":{"total":2,"items":[` + alertOne + `,` + alertTwo + `]}}`))
	})
	defer close()
	out, e := h.GetAlerts(context.Background(), alertQuery())
	if e != nil || len(out.Alerts) != 1 || out.Alerts[0].ID != "A2" || !out.Meta.Truncated || *out.Meta.TotalCount != 2 {
		t.Fatalf("%+v %v", out, e)
	}
}
func TestAlertFailureAndPagination(t *testing.T) {
	for _, scenario := range []string{"empty", "detail", "unknown_total", "cross_ci", "error_envelope", "bad_shape", "missing_count", "scan_limit", "duplicate", "boundary", "seconds"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if strings.HasSuffix(r.URL.Path, "getIncidentById") {
					if r.URL.Query().Get("incidentId") != "A1" {
						t.Error("detail ID")
					}
					if scenario == "missing_count" {
						w.Write([]byte(`{"id":"A1"}`))
					} else {
						w.Write([]byte(alertOne))
					}
					return
				}
				switch scenario {
				case "empty":
					w.Write([]byte(`{"data":{"total":0,"items":[]}}`))
				case "detail":
					w.Write([]byte(`{"data":{"total":1,"items":[{"id":"A1"}]}}`))
				case "error_envelope":
					w.Write([]byte(`{"code":500,"data":{"total":0,"items":[]}}`))
				case "bad_shape":
					w.Write([]byte(`{"data":{"total":0}}`))
				case "cross_ci":
					w.Write([]byte(`{"data":{"total":1,"items":[` + strings.ReplaceAll(alertOne, "CI001", "CI999") + `]}}`))
				case "missing_count":
					if calls > 1 {
						w.Write([]byte(`{"id":"A1"}`))
					} else {
						w.Write([]byte(`{"data":{"total":1,"items":[{"id":"A1"}]}}`))
					}
				case "scan_limit", "duplicate":
					w.Write([]byte(`{"data":{"total":3,"items":[` + alertOne + `,` + alertTwo + `]}}`))
				case "boundary":
					w.Write([]byte(`{"data":{"total":1,"items":[` + strings.ReplaceAll(strings.ReplaceAll(alertOne, "1794547800000", "1794553200000"), "1794547860000", "1794553200000") + `]}}`))
				case "seconds":
					if r.URL.Query().Get("firstBegin") != "1794546000" {
						t.Error("seconds")
					}
					w.Write([]byte(`{"data":{"total":1,"items":[` + strings.ReplaceAll(strings.ReplaceAll(alertOne, "1794547800000", "1794547800"), "1794547860000", "1794547860") + `]}}`))
				case "unknown_total":
					if calls == 1 {
						w.Write([]byte(`{"data":{"items":[` + alertOne + `,` + alertTwo + `]}}`))
					} else {
						if r.URL.Query().Get("pageNo") != "2" {
							t.Error("page base")
						}
						w.Write([]byte(`{"data":{"items":[]}}`))
					}
				}
			})
			defer close()
			if scenario == "scan_limit" {
				h.c.MaxPages = 1
			}
			if scenario == "unknown_total" {
				h.c.AlertTotalPath = ""
			}
			if scenario == "seconds" {
				h.c.AlertTimeUnit = "seconds"
			}
			out, e := h.GetAlerts(context.Background(), alertQuery())
			switch scenario {
			case "empty", "boundary":
				if e != nil || len(out.Alerts) != 0 {
					t.Fatalf("%+v %v", out, e)
				}
			case "detail", "seconds", "unknown_total":
				if e != nil || len(out.Alerts) != 1 {
					t.Fatalf("%+v %v", out, e)
				}
			default:
				if e == nil {
					t.Fatalf("expected error %+v", out)
				}
			}
		})
	}
}
func TestMetricsContractAndScope(t *testing.T) {
	calls := 0
	h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/monitor/openapi/v2/ci/getCiLastMetricValue" {
			t.Error("metric endpoint")
		}
		var body struct {
			CI      string   `json:"ciId"`
			Metrics []string `json:"metrics"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.CI != "CI001" || len(body.Metrics) != 1 || body.Metrics[0] != "system.cpu.pct_usage" {
			t.Error("metric body")
		}
		w.Write([]byte(`{"code":"BAT-0","data":[{"code":"system.cpu.pct_usage","value":"27.5","tags":false}]}`))
	})
	defer close()
	q := model.MonitorQuery{SystemID: "SYS001", CIID: "CI001", Metrics: []string{"system.cpu.pct_usage"}, Limit: 1}
	out, e := h.GetMetrics(context.Background(), q)
	if e != nil || len(out.Values) != 1 || out.Values[0].Value != "27.5" {
		t.Fatalf("%+v %v", out, e)
	}
	q.CIID = "CI999"
	if _, e = h.GetMetrics(context.Background(), q); e == nil || !strings.Contains(e.Error(), "permission_denied") {
		t.Fatalf("scope bypass %v", e)
	}
	if calls != 1 {
		t.Fatal("queried unauthorized CI")
	}
}
func TestMetricErrors(t *testing.T) {
	for _, body := range []string{`{"code":"BAT-2","data":[]}`, `{}`, `{"data":null}`, `{"data":[{"code":"unexpected","value":"1"}]}`, `{"data":[{"code":"cpu","value":12}]}`} {
		h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
		_, e := h.GetMetrics(context.Background(), model.MonitorQuery{SystemID: "SYS001", CIID: "CI001", Metrics: []string{"cpu"}, Limit: 1})
		close()
		if e == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestMonitoringScopePagination(t *testing.T) {
	for _, scenario := range []string{"paged", "incomplete", "wrong_system", "unknown_ci"} {
		t.Run(scenario, func(t *testing.T) {
			monitorCalls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/store/openapi/v2/resources/get":
					w.Write([]byte(`{"id":"SYS001","classCode":"System"}`))
				case "/store/openapi/v2/resources/query_related":
					var body struct {
						Page int `json:"pageNum"`
					}
					json.NewDecoder(r.Body).Decode(&body)
					if body.Page == 0 {
						w.Write([]byte(`{"totalRecords":2,"dataList":[{"id":"CI001"}]}`))
					} else {
						w.Write([]byte(`{"totalRecords":2,"dataList":[{"id":"CI002"}]}`))
					}
				case "/monitor/openapi/v2/ci/getCiLastMetricValue":
					monitorCalls++
					w.Write([]byte(`{"data":[]}`))
				default:
					t.Error("unexpected path")
				}
			}))
			defer s.Close()
			c, _ := config.Load()
			c.BaseURL = s.URL
			c.MaxResults = 1
			c.RelationType = "Contains"
			c.Allowed = []string{"SYS001"}
			if scenario == "incomplete" {
				c.MaxPages = 1
			}
			q := model.MonitorQuery{SystemID: "SYS001", CIID: "CI002", Metrics: []string{"cpu"}, Limit: 1}
			if scenario == "wrong_system" {
				q.SystemID = "SYS002"
			}
			if scenario == "unknown_ci" {
				q.CIID = "CI999"
			}
			out, e := NewHTTP(c).GetMetrics(context.Background(), q)
			if scenario == "paged" {
				if e != nil || len(out.Values) != 0 || monitorCalls != 1 {
					t.Fatalf("%+v %v", out, e)
				}
			} else {
				if e == nil || monitorCalls != 0 {
					t.Fatalf("scope bypass %v", e)
				}
			}
		})
	}
}

func TestAlertFractionalBoundary(t *testing.T) {
	h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("firstEnd") != "1794547800001" {
			t.Errorf("must round end upward: %s", r.URL.Query().Get("firstEnd"))
		}
		w.Write([]byte(`{"data":{"total":1,"items":[` + alertOne + `]}}`))
	})
	defer close()
	q := alertQuery()
	q.End = "2026-11-13T13:30:00.0005+08:00"
	out, e := h.GetAlerts(context.Background(), q)
	if e != nil || len(out.Alerts) != 1 {
		t.Fatalf("%+v %v", out, e)
	}
}

// Synthetic fixture follows the observed production shape without real identifiers or credentials.
func TestObservedAlertResponse(t *testing.T) {
	for _, scenario := range []string{"success", "no_timezone", "missing_ci", "wrong_ci", "wrong_page", "budget"} {
		t.Run(scenario, func(t *testing.T) {
			h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "getIncidentById") {
					switch scenario {
					case "missing_ci":
						w.Write([]byte(`{"id":"A-SAMPLE"}`))
					case "wrong_ci":
						w.Write([]byte(`{"id":"A-SAMPLE","resObjectId":"CI999"}`))
					default:
						w.Write([]byte(`{"id":"A-SAMPLE","resObjectId":"CI001"}`))
					}
					return
				}
				page, total, pages := 1, 1, 1
				if scenario == "wrong_page" {
					page = 2
				}
				if scenario == "budget" {
					total = 160559
					pages = 160559
				}
				response := map[string]any{"pageNo": page, "pageSize": 1, "totalPage": pages, "total": total, "records": []any{map[string]any{"id": "A-SAMPLE", "name": "ContainerBackoff", "entityName": "synthetic/pod", "severity": 1, "count": 8, "firstOccurTime": "2026-10-10 11:07:41", "lastOccurTime": "2026-10-10 11:19:55", "appKey": "must-not-be-returned"}}}
				json.NewEncoder(w).Encode(response)
			})
			defer close()
			h.c.AlertListPath = "/records"
			h.c.AlertTotalPath = "/total"
			h.c.AlertTimezone = "Asia/Shanghai"
			h.c.MaxResults = 1
			h.c.MaxPages = 1
			if scenario == "no_timezone" {
				h.c.AlertTimezone = ""
			}
			q := model.Query{SystemID: "SYS001", Start: "2026-10-10T11:00:00+08:00", End: "2026-10-10T12:00:00+08:00", Limit: 1}
			out, e := h.GetAlerts(context.Background(), q)
			if scenario != "success" {
				if e == nil {
					t.Fatalf("expected error %+v", out)
				}
				return
			}
			if e != nil || len(out.Alerts) != 1 || out.Alerts[0].CIID != "CI001" || out.Alerts[0].Severity != "warning" || out.Alerts[0].Count != 8 || out.Alerts[0].First.Format("2006-01-02T15:04:05Z07:00") != "2026-10-10T11:07:41+08:00" {
				t.Fatalf("%+v %v", out, e)
			}
			b, _ := json.Marshal(out)
			if strings.Contains(string(b), "must-not-be-returned") {
				t.Fatal("credential leak")
			}
		})
	}
}
