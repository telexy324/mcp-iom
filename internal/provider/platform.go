package provider

import (
	"bank-ops-mcp/internal/model"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"
)

func invalid() error { return fmt.Errorf("upstream_invalid_response") }
func decode(b []byte, v any) error {
	if json.Unmarshal(b, v) != nil {
		return invalid()
	}
	return nil
}

type resource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Class     string `json:"classCode"`
	ClassName string `json:"className"`
	Host      string `json:"ip"`
}
type resourcePage struct {
	Total *int       `json:"totalRecords"`
	Rows  []resource `json:"dataList"`
}

// system_id is the CMDB resource ID; the configured relation selects direct components only.
func (h *HTTP) GetSystemInfo(ctx context.Context, id string) (model.SystemInfo, error) {
	out := model.SystemInfo{SystemID: id, Components: []model.Component{}, Dependencies: []model.Dependency{}}
	b, e := h.request(ctx, "GET", h.c.CMDBPath, url.Values{"id": {id}, "required_fields": {"id,name,classCode"}}, nil)
	if e != nil {
		return out, e
	}
	var root *resource
	if e = decode(b, &root); e != nil {
		return out, e
	}
	if root == nil {
		out.Meta = meta("cmdb", 0, 0)
		return out, nil
	}
	if root.ID != id || root.Class == "" {
		return out, invalid()
	}
	out.SystemName = root.Name
	if h.c.RelationType == "" {
		return out, fmt.Errorf("upstream_mapping_required: CMDB_COMPONENT_RELATION")
	}
	b, e = h.request(ctx, "POST", "/store/openapi/v2/resources/query_related", url.Values{"resource_id": {id}, "relation_type_code": {h.c.RelationType}}, map[string]any{"pageNum": 0, "pageSize": h.c.MaxResults, "needCount": true, "requiredFields": []string{"id", "name", "classCode", "className", "ip"}})
	if e != nil {
		return out, e
	}
	var page resourcePage
	if e = decode(b, &page); e != nil {
		return out, e
	}
	if page.Rows == nil || page.Total == nil || *page.Total < -1 {
		return out, invalid()
	}
	seen := map[string]bool{id: true}
	for _, r := range page.Rows {
		if r.ID == "" || r.Class == "" || seen[r.ID] {
			return out, invalid()
		}
		seen[r.ID] = true
		kind := r.ClassName
		if kind == "" {
			kind = "unrecognized:" + r.Class
		}
		out.Components = append(out.Components, model.Component{CIID: r.ID, Name: r.Name, Type: kind, Host: r.Host})
	}
	if len(out.Components) > h.c.MaxResults {
		return out, invalid()
	}
	out.Meta = meta("cmdb", len(out.Components), h.c.MaxResults)
	if *page.Total < 0 {
		out.Meta.TotalCount = nil
		out.Meta.Truncated = len(page.Rows) == h.c.MaxResults
	} else {
		out.Meta.TotalCount = page.Total
		out.Meta.Truncated = *page.Total > len(page.Rows)
	}
	// Relations are read explicitly; membership alone never implies a dependency.
	ids := []string{id}
	for _, r := range page.Rows {
		ids = append(ids, r.ID)
	}
	for _, src := range ids {
		b, e = h.request(ctx, "GET", "/store/openapi/v2/relations/query", url.Values{"src_id": {src}, "page_index": {"0"}, "page_size": {strconv.Itoa(h.c.MaxResults)}, "need_count": {"true"}}, nil)
		if e != nil {
			return out, e
		}
		var rel struct {
			Total *int `json:"totalRecords"`
			Rows  []struct {
				Src   string `json:"srcId"`
				Dst   string `json:"dstId"`
				Kind  string `json:"typeCode"`
				State string `json:"state"`
			} `json:"dataList"`
		}
		if e = decode(b, &rel); e != nil {
			return out, e
		}
		if rel.Rows == nil || rel.Total == nil || len(rel.Rows) > h.c.MaxResults {
			return out, invalid()
		}
		if *rel.Total > len(rel.Rows) || (*rel.Total < 0 && len(rel.Rows) == h.c.MaxResults) {
			out.Meta.Truncated = true
		}
		for _, r := range rel.Rows {
			if r.Src != src || r.Dst == "" || r.Kind == "" {
				return out, invalid()
			}
			if seen[r.Dst] && r.State == "APPLY" {
				if len(out.Dependencies) == h.c.MaxResults {
					out.Meta.Truncated = true
					continue
				}
				out.Dependencies = append(out.Dependencies, model.Dependency{Source: r.Src, Target: r.Dst, Relation: r.Kind})
			}
		}
	}
	return out, nil
}

type ticket struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Title  string `json:"title"`
	Model  string `json:"model_id"`
}

func (h *HTTP) SearchChanges(ctx context.Context, q model.Query) (model.ChangeResult, error) {
	out := model.ChangeResult{SystemID: q.SystemID, Changes: []model.Change{}}
	if len(h.c.Models) == 0 || h.c.SystemField == "" || h.c.StartField == "" || h.c.EndField == "" {
		return out, fmt.Errorf("upstream_mapping_required: ITSM model and actual-time fields")
	}
	models := []string{}
	for id := range h.c.Models {
		models = append(models, id)
	}
	sort.Strings(models)
	seen := map[string]bool{}
	complete := false
	// Creation/update times cannot safely bound actual execution time. Scan only approved models,
	// with a hard page budget, then filter actual form timestamps locally.
	for page := 1; page <= h.c.MaxPages; page++ {
		b, e := h.request(ctx, "POST", h.c.ChangesPath, nil, map[string]any{"page_index": page, "page_size": h.c.MaxResults, "model_ids": models, "order_by": "createTime", "sort_rule": false})
		if e != nil {
			return out, e
		}
		var batch struct {
			Count *int     `json:"counts"`
			Rows  []ticket `json:"ticket_list"`
		}
		if e = decode(b, &batch); e != nil {
			return out, e
		}
		if batch.Rows == nil || batch.Count == nil || *batch.Count < 0 || len(batch.Rows) > h.c.MaxResults {
			return out, invalid()
		}
		for _, t := range batch.Rows {
			if t.ID == "" || seen[t.ID] || h.c.Models[t.Model] == "" {
				return out, invalid()
			}
			seen[t.ID] = true
			b, e = h.request(ctx, "GET", "/itsm/openapi/v3/tickets/queryTicketFormById", url.Values{"ticketId": {t.ID}}, nil)
			if e != nil {
				return out, e
			}
			var form struct {
				Data map[string]json.RawMessage `json:"formData"`
			}
			if e = decode(b, &form); e != nil {
				return out, e
			}
			if form.Data == nil {
				return out, invalid()
			}
			str := func(key string) (string, error) {
				v, ok := form.Data[key]
				if !ok || string(v) == "null" {
					return "", nil
				}
				var s string
				if json.Unmarshal(v, &s) != nil {
					return "", invalid()
				}
				return s, nil
			}
			system, e := str(h.c.SystemField)
			if e != nil || system == "" {
				return out, fmt.Errorf("upstream_mapping_error: system field")
			}
			if system != q.SystemID {
				continue
			}
			start, e := str(h.c.StartField)
			if e != nil {
				return out, e
			}
			end, e := str(h.c.EndField)
			if e != nil {
				return out, e
			}
			if start == "" && end == "" {
				continue
			}
			a, e := time.Parse(time.RFC3339, start)
			z, f := time.Parse(time.RFC3339, end)
			if e != nil || f != nil || z.Before(a) {
				return out, fmt.Errorf("upstream_mapping_error: actual times require RFC3339")
			}
			if !overlap(q, a, z) {
				continue
			}
			b, e = h.request(ctx, "GET", "/itsm/openapi/v3/tickets/getResRelation", url.Values{"ticket_id": {t.ID}}, nil)
			if e != nil {
				return out, e
			}
			// The supplied document describes an array of arrays of single-field objects.
			var relations [][]map[string]json.RawMessage
			if e = decode(b, &relations); e != nil {
				return out, e
			}
			if relations == nil {
				return out, invalid()
			}
			ci := []string{}
			ciSeen := map[string]bool{}
			match := len(q.CIIDs) == 0
			for _, row := range relations {
				found := false
				for _, obj := range row {
					if raw, ok := obj["res_id"]; ok {
						var id string
						if json.Unmarshal(raw, &id) != nil || id == "" {
							return out, invalid()
						}
						found = true
						if !ciSeen[id] {
							if len(ci) >= h.c.MaxResults {
								return out, fmt.Errorf("upstream_ci_limit_exceeded")
							}
							ci = append(ci, id)
							ciSeen[id] = true
						}
						match = match || matches(q.CIIDs, id)
					}
				}
				if !found {
					return out, invalid()
				}
			}
			if !match {
				continue
			}
			status := "unknown"
			if h.c.StatusField != "" {
				status, e = str(h.c.StatusField)
				if e != nil {
					return out, e
				}
				if status == "" {
					status = "unknown"
				} else {
					status = "unrecognized:" + status
				}
			}
			desc := ""
			if h.c.DescriptionField != "" {
				desc, e = str(h.c.DescriptionField)
				if e != nil {
					return out, e
				}
			}
			id := t.Number
			if id == "" {
				id = t.ID
			}
			out.Changes = append(out.Changes, model.Change{ID: id, SystemID: q.SystemID, RecordType: h.c.Models[t.Model], CIIDs: ci, Title: t.Title, Description: desc, Start: a, End: z, TimeType: "actual", Status: status})
		}
		if len(seen) > *batch.Count {
			return out, invalid()
		}
		if len(seen) == *batch.Count {
			complete = true
			break
		}
		if len(batch.Rows) == 0 {
			return out, invalid()
		}
	}
	if !complete {
		return model.ChangeResult{}, fmt.Errorf("upstream_scan_limit_exceeded: narrow approved model scope or increase MAX_UPSTREAM_PAGES")
	}
	sort.Slice(out.Changes, func(i, j int) bool { return out.Changes[i].Start.After(out.Changes[j].Start) })
	out.Meta = meta("itsm", len(out.Changes), q.Limit)
	if len(out.Changes) > q.Limit {
		out.Changes = out.Changes[:q.Limit]
	}
	return out, nil
}
