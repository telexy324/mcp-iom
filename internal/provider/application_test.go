package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestApplicationAlerts(t *testing.T) {
	for _, scenario := range []string{"match", "other", "detail", "missing", "unknown", "bad_lookup"} {
		t.Run(scenario, func(t *testing.T) {
			incidentCalls := 0
			h, close := monitoringServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/alert/openapi/v2/application/queryByName":
					if r.URL.Query().Get("name") != "支付应用" {
						t.Error("name encoding")
					}
					if scenario == "unknown" {
						w.Write([]byte(`""`))
					} else if scenario == "bad_lookup" {
						w.Write([]byte(`{"error":"denied"}`))
					} else {
						w.Write([]byte(`"synthetic-app-key"`))
					}
				case "/alert/openapi/v2/incident/query":
					incidentCalls++
					row := strings.TrimSuffix(alertOne, "}")
					if scenario != "detail" && scenario != "missing" {
						key := "synthetic-app-key"
						if scenario == "other" {
							key = "other-app"
						}
						row += `,"appKey":"` + key + `"`
					}
					row += "}"
					w.Write([]byte(`{"data":{"total":1,"items":[` + row + `]}}`))
				case "/alert/openapi/v2/incident/getIncidentById":
					if scenario == "missing" {
						w.Write([]byte(`{"id":"A1"}`))
					} else {
						w.Write([]byte(`{"id":"A1","appKey":"synthetic-app-key"}`))
					}
				default:
					t.Errorf("unexpected %s", r.URL.Path)
				}
			})
			defer close()
			q := alertQuery()
			q.ApplicationName = "支付应用"
			out, e := h.GetAlerts(context.Background(), q)
			switch scenario {
			case "missing", "bad_lookup":
				if e == nil {
					t.Fatal("expected error")
				}
			case "other", "unknown":
				if e != nil || len(out.Alerts) != 0 {
					t.Fatalf("%+v %v", out, e)
				}
			case "match", "detail":
				if e != nil || len(out.Alerts) != 1 || out.Alerts[0].ApplicationName != "支付应用" {
					t.Fatalf("%+v %v", out, e)
				}
			}
			if scenario == "unknown" && incidentCalls != 0 {
				t.Fatal("unknown app triggered scan")
			}
		})
	}
}
func TestMockApplicationFilter(t *testing.T) {
	m, e := NewMock("../../testdata/mock")
	if e != nil {
		t.Fatal(e)
	}
	q := alertQuery()
	q.ApplicationName = "示例支付应用"
	out, e := m.GetAlerts(context.Background(), q)
	if e != nil || len(out.Alerts) != 1 {
		t.Fatalf("%+v %v", out, e)
	}
	q.ApplicationName = "其他应用"
	out, e = m.GetAlerts(context.Background(), q)
	if e != nil || len(out.Alerts) != 0 {
		t.Fatal("cross application result")
	}
}
