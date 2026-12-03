package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Parameters are the platform's native query parameters and JSON body.
// No business filters, pagination defaults or response projection are applied.
type ListQuery struct {
	Query map[string][]string `json:"query,omitempty" jsonschema:"Native URL query parameters; each value is an array of strings"`
	Body  map[string]any      `json:"body,omitempty" jsonschema:"Native JSON request body for CMDB and ITSM POST queries"`
}
type ListResult struct {
	Data any `json:"data"`
}

func (h *HTTP) List(ctx context.Context, kind string, q ListQuery) (ListResult, error) {
	path, method := "", "GET"
	switch kind {
	case "cmdb_resources":
		path = "/store/openapi/v2/resources/query"
		method = "POST"
	case "tickets":
		path = h.c.ChangesPath
		method = "POST"
	case "alerts":
		path = h.c.AlertsPath
	case "monitor_resources":
		path = "/monitor/openapi/v2/ci/list"
	default:
		return ListResult{}, fmt.Errorf("invalid_argument: unknown list query")
	}
	var body any
	if q.Body != nil {
		body = q.Body
	} else if method == "POST" {
		body = map[string]any{}
	}
	values := url.Values{}
	for k, v := range q.Query {
		values[k] = append([]string{}, v...)
	}
	b, e := h.request(ctx, method, path, values, body)
	if e != nil {
		return ListResult{}, e
	}
	// Preserve JSON shape and numeric precision; preserve non-JSON responses as text.
	if json.Valid(b) {
		var value any
		decoder := json.NewDecoder(strings.NewReader(string(b)))
		decoder.UseNumber()
		if e := decoder.Decode(&value); e != nil {
			return ListResult{}, e
		}
		return ListResult{Data: h.scrubLog(value)}, nil
	}
	return ListResult{Data: "[non-JSON upstream response omitted]"}, nil
}
