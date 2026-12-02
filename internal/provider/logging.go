package provider

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

var privateLogText = regexp.MustCompile(`(?i)(bearer\s+[^\s";,]+)|((?:password|secret|token|api[_-]?key|app[_-]?key)\s*[:=]\s*[^\s,;]+)|([A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,})|\b1[3-9][0-9]{9}\b`)

func (h *HTTP) logText(s string) string {
	for _, secret := range []string{h.c.Token, h.c.APIKey, h.c.AppKey, h.c.HeaderValue} {
		if secret != "" {
			for _, value := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
				s = strings.ReplaceAll(s, value, "[REDACTED]")
			}
		}
	}
	return privateLogText.ReplaceAllString(s, "[REDACTED]")
}
func sensitiveLogKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(key))
	for _, part := range []string{"password", "passwd", "secret", "token", "apikey", "appkey", "authorization", "cookie", "credential", "email", "phone", "mobile", "identity", "身份证", "手机号", "密码"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return key == "headers" || key == "defaultvalue"
}
func (h *HTTP) scrubLog(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, value := range x {
			if sensitiveLogKey(k) {
				out[h.logText(k)] = "[REDACTED]"
			} else {
				out[h.logText(k)] = h.scrubLog(value)
			}
		}
		return out
	case []any:
		for i := range x {
			x[i] = h.scrubLog(x[i])
		}
		return x
	case string:
		return h.logText(x)
	default:
		return v
	}
}
func (h *HTTP) logBody(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if len(b) > h.c.MaxBody {
		return "[OMITTED: response exceeds size limit]"
	}
	// Unknown/partial text may contain secrets in arbitrary formats; never dump it verbatim.
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(b)))
	decoder.UseNumber()
	if !json.Valid(b) || decoder.Decode(&value) != nil {
		return "[OMITTED: non-JSON body]"
	}
	safe, e := json.Marshal(h.scrubLog(value))
	if e != nil {
		return "[OMITTED]"
	}
	limit := h.c.LogBodyLimit
	if limit < 1 {
		limit = 4096
	}
	runes := []rune(string(safe))
	if len(runes) > limit {
		return string(runes[:limit]) + "…[TRUNCATED]"
	}
	return string(safe)
}
