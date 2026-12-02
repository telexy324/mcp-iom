package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// queryByName documents a string response; unknown envelopes fail closed.
func (h *HTTP) applicationKey(ctx context.Context, name string) (string, error) {
	if strings.TrimSpace(name) != name || len([]rune(name)) == 0 || len([]rune(name)) > 128 {
		return "", fmt.Errorf("invalid_argument: application_name")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("invalid_argument: application_name")
		}
	}
	b, e := h.request(ctx, "GET", "/alert/openapi/v2/application/queryByName", url.Values{"name": {name}}, nil)
	if e != nil {
		return "", e
	}
	var key string
	if string(b) == "null" {
		return "", invalid()
	}
	if json.Unmarshal(b, &key) != nil {
		return "", fmt.Errorf("upstream_mapping_error: application lookup expects a JSON string")
	}
	if len(key) > 256 || key != strings.TrimSpace(key) {
		return "", invalid()
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return "", invalid()
		}
	}
	return key, nil
}
