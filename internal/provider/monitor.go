package provider

import (
	"bank-ops-mcp/internal/model"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Resolve only direct components using the configured CMDB relation. Never trust a caller's CI ID.
func (h *HTTP) scopedCIs(ctx context.Context, system string, requested []string) ([]string, error) {
	if len(h.c.Allowed) > 0 && !matches(h.c.Allowed, system) {
		return nil, fmt.Errorf("permission_denied: system outside allowed scope")
	}
	if h.c.RelationType == "" {
		return nil, fmt.Errorf("upstream_mapping_required: CMDB_COMPONENT_RELATION")
	}
	b, e := h.request(ctx, "GET", h.c.CMDBPath, url.Values{"id": {system}, "required_fields": {"id,name,classCode"}}, nil)
	if e != nil {
		return nil, e
	}
	var root *resource
	if e = decode(b, &root); e != nil {
		return nil, e
	}
	if root == nil {
		if len(requested) > 0 {
			return nil, fmt.Errorf("permission_denied: CI outside system")
		}
		return []string{}, nil
	}
	if root.ID != system || root.Class == "" {
		return nil, invalid()
	}
	ids := []string{}
	seen := map[string]bool{}
	for page := 0; page < h.c.MaxPages; page++ {
		b, e = h.request(ctx, "POST", "/store/openapi/v2/resources/query_related", url.Values{"resource_id": {system}, "relation_type_code": {h.c.RelationType}}, map[string]any{"pageNum": page, "pageSize": h.c.MaxResults, "needCount": true, "requiredFields": []string{"id"}, "orderFields": []string{"id:asc"}})
		if e != nil {
			return nil, e
		}
		var batch resourcePage
		if e = decode(b, &batch); e != nil {
			return nil, e
		}
		if batch.Rows == nil || batch.Total == nil || *batch.Total < -1 || len(batch.Rows) > h.c.MaxResults {
			return nil, invalid()
		}
		for _, r := range batch.Rows {
			if r.ID == "" || seen[r.ID] {
				return nil, invalid()
			}
			seen[r.ID] = true
			ids = append(ids, r.ID)
		}
		complete := (*batch.Total >= 0 && len(ids) == *batch.Total) || (*batch.Total == -1 && len(batch.Rows) < h.c.MaxResults)
		if *batch.Total >= 0 && len(ids) > *batch.Total {
			return nil, invalid()
		}
		if complete {
			if len(requested) == 0 {
				if len(ids) > h.c.MaxResults {
					return nil, fmt.Errorf("upstream_ci_limit_exceeded: specify ci_ids")
				}
				return ids, nil
			}
			out := []string{}
			selected := map[string]bool{}
			for _, id := range requested {
				if !seen[id] {
					return nil, fmt.Errorf("permission_denied: CI outside system")
				}
				if !selected[id] {
					out = append(out, id)
					selected[id] = true
				}
			}
			return out, nil
		}
		if len(batch.Rows) == 0 {
			return nil, invalid()
		}
	}
	return nil, fmt.Errorf("upstream_scan_limit_exceeded: CMDB scope incomplete")
}

// JSON pointer configuration is necessary because the Alert document omits the list envelope.
func jsonAt(b []byte, pointer string) (json.RawMessage, error) {
	raw := json.RawMessage(b)
	if pointer == "$" {
		return raw, nil
	}
	if pointer == "" || !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("upstream_mapping_required: ALERT_LIST_JSON_POINTER")
	}
	for _, part := range strings.Split(pointer[1:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return nil, invalid()
		}
		var ok bool
		raw, ok = obj[part]
		if !ok {
			return nil, invalid()
		}
	}
	return raw, nil
}

// Error envelopes must not be interpreted as an empty successful result.
func checkEnvelope(b []byte) error {
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil {
		return invalid()
	}
	for _, key := range []string{"code", "statusCode", "errCode"} {
		if raw, ok := obj[key]; ok {
			value := strings.Trim(string(raw), "\"")
			if value != "200" && value != "BAT-0" && value != "0" {
				return fmt.Errorf("upstream_application_error")
			}
		}
	}
	if raw, ok := obj["success"]; ok && string(raw) != "true" {
		return fmt.Errorf("upstream_application_error")
	}
	if raw, ok := obj["status"]; ok && string(raw) == "false" {
		return fmt.Errorf("upstream_application_error")
	}
	return nil
}

type alertRecord struct {
	AppKey      string          `json:"appKey"`
	ID          string          `json:"id"`
	CIID        string          `json:"resObjectId"`
	Name        string          `json:"name"`
	Severity    json.RawMessage `json:"severity"`
	First       json.RawMessage `json:"firstOccurTime"`
	Last        json.RawMessage `json:"lastOccurTime"`
	Count       *int            `json:"count"`
	Description string          `json:"description"`
}

// String timestamps do not determine the units of numeric request parameters.
func (h *HTTP) parseAlertTime(raw json.RawMessage) (time.Time, error) {
	var n int64
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}, invalid()
	}
	if json.Unmarshal(raw, &n) == nil {
		if n < 0 {
			return time.Time{}, invalid()
		}
		t := h.alertTime(n)
		if t.Year() > 9999 {
			return time.Time{}, invalid()
		}
		return t, nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return time.Time{}, invalid()
	}
	if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
		return t, nil
	}
	if h.c.AlertTimezone == "" {
		return time.Time{}, fmt.Errorf("upstream_mapping_required: ALERT_TIMEZONE for local alert timestamps")
	}
	loc, e := time.LoadLocation(h.c.AlertTimezone)
	if e != nil {
		return time.Time{}, fmt.Errorf("upstream_mapping_error: ALERT_TIMEZONE")
	}
	t, e := time.ParseInLocation("2006-01-02 15:04:05", value, loc)
	if e != nil {
		return time.Time{}, fmt.Errorf("upstream_mapping_error: invalid alert timestamp")
	}
	return t, nil
}
func missingAlertTime(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

func (h *HTTP) alertTime(v int64) time.Time {
	if h.c.AlertTimeUnit == "seconds" {
		return time.Unix(v, 0).UTC()
	}
	return time.UnixMilli(v).UTC()
}
func (h *HTTP) alertStamp(t time.Time) string {
	if h.c.AlertTimeUnit == "seconds" {
		return strconv.FormatInt(t.Unix(), 10)
	}
	return strconv.FormatInt(t.UnixMilli(), 10)
}

// Round the upstream end upward so fractional boundaries cannot drop a valid record.
// The exact half-open boundary is applied again after decoding.
func (h *HTTP) alertEndStamp(t time.Time) string {
	unit := time.Millisecond
	if h.c.AlertTimeUnit == "seconds" {
		unit = time.Second
	}
	rounded := t.Truncate(unit)
	if rounded.Before(t) {
		rounded = rounded.Add(unit)
	}
	return h.alertStamp(rounded)
}
func (h *HTTP) GetAlerts(ctx context.Context, q model.Query) (model.AlertResult, error) {
	out := model.AlertResult{SystemID: q.SystemID, Alerts: []model.Alert{}}
	if h.c.AlertListPath == "" {
		return out, fmt.Errorf("upstream_mapping_required: ALERT_LIST_JSON_POINTER")
	}
	start, e := time.Parse(time.RFC3339, q.Start)
	end, f := time.Parse(time.RFC3339, q.End)
	if e != nil || f != nil || !start.Before(end) || end.Sub(start) > time.Duration(h.c.Days)*24*time.Hour || q.Limit < 1 || q.Limit > h.c.MaxResults {
		return out, fmt.Errorf("invalid_argument: alert query")
	}
	ids, e := h.scopedCIs(ctx, q.SystemID, q.CIIDs)
	if e != nil {
		return out, e
	}
	appKey := ""
	if q.ApplicationName != "" {
		appKey, e = h.applicationKey(ctx, q.ApplicationName)
		if e != nil {
			return out, e
		}
		if appKey == "" {
			out.Meta = meta("alert", 0, q.Limit)
			return out, nil
		}
	}
	seen := map[string]bool{}
	pages := 0
	for _, ci := range ids {
		read := 0
		complete := false
		expected := -2
		for page := 1; pages < h.c.MaxPages; page++ {
			pages++
			b, e := h.request(ctx, "GET", h.c.AlertsPath, url.Values{"resObjectId": {ci}, "firstBegin": {h.alertStamp(start)}, "firstEnd": {h.alertEndStamp(end)}, "pageNo": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(h.c.MaxResults)}, "selectMain": {"false"}}, nil)
			if e != nil {
				return out, e
			}
			// Root arrays are accepted only when explicitly configured.
			if h.c.AlertListPath != "$" {
				if e = checkEnvelope(b); e != nil {
					return out, e
				}
			}
			raw, e := jsonAt(b, h.c.AlertListPath)
			if e != nil {
				return out, e
			}
			var rows []alertRecord
			if e = decode(raw, &rows); e != nil {
				return out, e
			}
			if rows == nil || len(rows) > h.c.MaxResults {
				return out, invalid()
			}
			total := -1
			if h.c.AlertTotalPath != "" {
				raw, e = jsonAt(b, h.c.AlertTotalPath)
				if e != nil {
					return out, e
				}
				if string(raw) != "null" {
					if json.Unmarshal(raw, &total) != nil || total < 0 {
						return out, invalid()
					}
				}
			}
			if expected != -2 && expected != total {
				return out, fmt.Errorf("upstream_pagination_changed")
			}
			expected = total
			if h.c.AlertListPath == "/records" {
				var paging struct {
					Page  *int `json:"pageNo"`
					Size  *int `json:"pageSize"`
					Pages *int `json:"totalPage"`
				}
				if json.Unmarshal(b, &paging) != nil {
					return out, invalid()
				}
				if paging.Page != nil && *paging.Page != page {
					return out, fmt.Errorf("upstream_pagination_changed")
				}
				if paging.Size != nil && (*paging.Size < 1 || *paging.Size != h.c.MaxResults) {
					return out, fmt.Errorf("upstream_pagination_changed")
				}
				if paging.Pages != nil {
					if *paging.Pages < 0 {
						return out, invalid()
					}
					if total > 0 {
						expectedPages := (total-1)/h.c.MaxResults + 1
						if *paging.Pages != expectedPages {
							return out, invalid()
						}
					}
				}
			}
			read += len(rows)
			if total >= 0 && read > total {
				return out, invalid()
			}
			for _, row := range rows {
				if row.ID == "" || seen[row.ID] {
					return out, invalid()
				}
				seen[row.ID] = true
				if missingAlertTime(row.First) || missingAlertTime(row.Last) || row.Count == nil || len(row.Severity) == 0 || row.CIID == "" || (appKey != "" && row.AppKey == "") {
					b, e = h.request(ctx, "GET", "/alert/openapi/v2/incident/getIncidentById", url.Values{"incidentId": {row.ID}}, nil)
					if e != nil {
						return out, e
					}
					id := row.ID
					detail := alertRecord{}
					if e = decode(b, &detail); e != nil {
						return out, e
					}
					if detail.ID != id {
						return out, invalid()
					}
					if detail.AppKey != "" {
						if row.AppKey != "" && row.AppKey != detail.AppKey {
							return out, invalid()
						}
						row.AppKey = detail.AppKey
					}
					if detail.CIID != "" {
						if row.CIID != "" && row.CIID != detail.CIID {
							return out, invalid()
						}
						row.CIID = detail.CIID
					}
					if missingAlertTime(row.First) {
						row.First = detail.First
					}
					if missingAlertTime(row.Last) {
						row.Last = detail.Last
					}
					if row.Count == nil {
						row.Count = detail.Count
					}
					if len(row.Severity) == 0 {
						row.Severity = detail.Severity
					}
					if row.Name == "" {
						row.Name = detail.Name
					}
					if row.Description == "" {
						row.Description = detail.Description
					}

				}
				if row.CIID == "" {
					return out, fmt.Errorf("upstream_mapping_required: alert resObjectId missing in list and detail")
				}
				if row.CIID != ci || missingAlertTime(row.First) || missingAlertTime(row.Last) || row.Count == nil || len(row.Severity) == 0 || string(row.Severity) == "null" || *row.Count < 0 {
					return out, invalid()
				}
				if appKey != "" {
					if row.AppKey == "" {
						return out, fmt.Errorf("upstream_mapping_required: alert appKey missing")
					}
					if row.AppKey != appKey {
						continue
					}
				}
				first, e := h.parseAlertTime(row.First)
				if e != nil {
					return out, e
				}
				last, e := h.parseAlertTime(row.Last)
				if e != nil {
					return out, e
				}
				if last.Before(first) {
					return out, invalid()
				}
				if first.Before(start) || !first.Before(end) {
					continue
				}
				var level string
				if json.Unmarshal(row.Severity, &level) != nil {
					var n int
					if json.Unmarshal(row.Severity, &n) != nil {
						return out, invalid()
					}
					level = strconv.Itoa(n)
				}
				severity, ok := map[string]string{"3": "critical", "2": "error", "1": "warning", "0": "ok", "-1": "remind"}[level]
				if !ok {
					severity = "unrecognized:" + level
				}
				out.Alerts = append(out.Alerts, model.Alert{ApplicationName: q.ApplicationName, ID: row.ID, SystemID: q.SystemID, CIID: ci, Name: row.Name, Severity: severity, First: first, Last: last, Count: *row.Count, Summary: row.Description})
			}
			if (total >= 0 && read == total) || (total < 0 && len(rows) < h.c.MaxResults) {
				complete = true
				break
			}
			if len(rows) == 0 {
				return out, invalid()
			}
		}
		if !complete {
			return model.AlertResult{}, fmt.Errorf("upstream_scan_limit_exceeded: alerts")
		}
	}
	sort.Slice(out.Alerts, func(i, j int) bool {
		if out.Alerts[i].First.Equal(out.Alerts[j].First) {
			return out.Alerts[i].ID < out.Alerts[j].ID
		}
		return out.Alerts[i].First.After(out.Alerts[j].First)
	})
	out.Meta = meta("alert", len(out.Alerts), q.Limit)
	if len(out.Alerts) > q.Limit {
		out.Alerts = out.Alerts[:q.Limit]
	}
	return out, nil
}

func (h *HTTP) GetMetrics(ctx context.Context, q model.MonitorQuery) (model.MonitorResult, error) {
	out := model.MonitorResult{SystemID: q.SystemID, CIID: q.CIID, Values: []model.MetricValue{}}
	if len(q.Metrics) == 0 || len(q.Metrics) > h.c.MaxResults || q.Limit < 1 || q.Limit > h.c.MaxResults {
		return out, fmt.Errorf("invalid_argument: metric query")
	}
	if _, e := h.scopedCIs(ctx, q.SystemID, []string{q.CIID}); e != nil {
		return out, e
	}
	b, e := h.request(ctx, "POST", h.c.MonitorPath, nil, map[string]any{"ciId": q.CIID, "metrics": q.Metrics})
	if e != nil {
		return out, e
	}
	if e = checkEnvelope(b); e != nil {
		return out, e
	}
	var response struct {
		Data []struct {
			Code  string  `json:"code"`
			Value *string `json:"value"`
			Tags  *bool   `json:"tags"`
		} `json:"data"`
	}
	if e = decode(b, &response); e != nil {
		return out, e
	}
	if response.Data == nil {
		return out, invalid()
	}
	for _, v := range response.Data {
		if v.Code == "" || !matches(q.Metrics, v.Code) || v.Value == nil {
			return out, invalid()
		}

		out.Values = append(out.Values, model.MetricValue{Code: v.Code, Value: *v.Value, Tags: v.Tags})
	}
	out.Meta = meta("monitor_latest", len(out.Values), q.Limit)
	if len(out.Values) > q.Limit {
		out.Values = out.Values[:q.Limit]
	}
	return out, nil
}
