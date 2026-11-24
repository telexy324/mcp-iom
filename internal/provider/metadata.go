package provider

import (
	"bank-ops-mcp/internal/model"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Metadata exposes only mapping identifiers, never field defaults or HTTP headers.
type MetadataItem struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
}
type MetadataResult struct {
	Items []MetadataItem `json:"items"`
	Meta  model.Meta     `json:"meta"`
}

var metadataCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (h *HTTP) QueryMetadata(ctx context.Context, kind, filter string) (MetadataResult, error) {
	out := MetadataResult{Items: []MetadataItem{}}
	path := ""
	values := url.Values{}
	switch kind {
	case "cmdb_relation_types":
		path = "/store/openapi/v2/models/relations/types/get_all"
		if filter != "" {
			return out, fmt.Errorf("invalid_argument: relation types do not accept a filter")
		}
	case "cmdb_attributes":
		if !metadataCode.MatchString(filter) {
			return out, fmt.Errorf("invalid_argument: class code required")
		}
		path = "/store/openapi/v2/models/attrs/get_by_class"
		values.Set("class_code", filter)
		values.Set("required_fields", "id,code,name,type")
	case "itsm_fields":
		if len([]rune(filter)) > 128 {
			return out, fmt.Errorf("invalid_argument: keyword too long")
		}
		path = "/itsm/openapi/v3/field/query"
		if filter != "" {
			values.Set("keyword", filter)
		}
	default:
		return out, fmt.Errorf("invalid_argument: unsupported metadata query")
	}
	b, e := h.request(ctx, "GET", path, values, nil)
	if e != nil {
		return out, e
	}
	var rows []MetadataItem
	if kind == "itsm_fields" {
		var envelope struct {
			Fields []MetadataItem `json:"field_list"`
		}
		if e = json.Unmarshal(b, &envelope); e != nil {
			return out, invalid()
		}
		rows = envelope.Fields
	} else {
		if e = json.Unmarshal(b, &rows); e != nil {
			return out, invalid()
		}
	}
	if rows == nil {
		return out, invalid()
	}
	for _, r := range rows {
		if r.ID == "" || r.Code == "" {
			return out, invalid()
		}
	}
	out.Meta = meta(kind, len(rows), h.c.MaxResults)
	if len(rows) > h.c.MaxResults {
		rows = rows[:h.c.MaxResults]
	}
	for _, r := range rows {
		r.ID = h.metadataText(r.ID)
		r.Code = h.metadataText(r.Code)
		r.Name = h.metadataText(r.Name)
		r.Type = h.metadataText(r.Type)
		out.Items = append(out.Items, r)
	}
	return out, nil
}
func (h *HTTP) metadataText(s string) string {
	for _, key := range []string{h.c.APIKey, h.c.AppKey, h.c.HeaderValue, h.c.Token} {
		if key != "" {
			s = strings.ReplaceAll(s, key, "[REDACTED]")
		}
	}
	r := []rune(s)
	if len(r) > h.c.TextLimit {
		return string(r[:h.c.TextLimit]) + "…"
	}
	return s
}
