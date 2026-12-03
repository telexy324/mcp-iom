package config

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	EnableBasicQueries                                                                                                             bool
	UpstreamLog                                                                                                                    string
	LogBodyLimit                                                                                                                   int
	Addr, Port, Path, Token, Mode, MockDir, BaseURL, HeaderName, HeaderValue, CMDBPath, ChangesPath, AlertsPath, GinMode, LogLevel string
	Days, MaxResults, Timeout, MaxBody, TextLimit                                                                                  int
	Allowed                                                                                                                        []string
	APIKey, AppKey, RelationType, SystemField, StartField, EndField, StatusField, DescriptionField                                 string
	Models                                                                                                                         map[string]string
	MaxPages                                                                                                                       int
	AlertListPath, AlertTotalPath, AlertTimeUnit, AlertTimezone, MonitorPath                                                       string
}

func env(k, d string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return d
}
func Load() (c Config, err error) {
	c = Config{Addr: env("MCP_LISTEN_ADDR", "127.0.0.1"), Port: env("PORT", "8080"), Path: env("MCP_PATH", "/mcp"), Token: env("MCP_AUTH_TOKEN", ""), Mode: env("DATA_MODE", "mock"), MockDir: env("MOCK_DATA_DIR", "testdata/mock"), BaseURL: env("OPS_API_BASE_URL", ""), HeaderName: env("OPS_API_HEADER_NAME", ""), HeaderValue: env("OPS_API_HEADER_VALUE", ""), CMDBPath: env("OPS_CMDB_PATH", "/store/openapi/v2/resources/get"), ChangesPath: env("OPS_CHANGES_PATH", "/itsm/openapi/v3/tickets/query"), AlertsPath: env("OPS_ALERTS_PATH", "/alert/openapi/v2/incident/query"), GinMode: env("GIN_MODE", "debug"), LogLevel: env("LOG_LEVEL", "info")}
	c.EnableBasicQueries, err = strconv.ParseBool(env("ENABLE_BASIC_QUERIES", "false"))
	if err != nil {
		return c, fmt.Errorf("invalid ENABLE_BASIC_QUERIES")
	}
	c.UpstreamLog = env("UPSTREAM_LOG", "off")
	if c.UpstreamLog != "off" && c.UpstreamLog != "summary" && c.UpstreamLog != "body" {
		return c, fmt.Errorf("invalid UPSTREAM_LOG")
	}
	var level slog.Level
	if e := level.UnmarshalText([]byte(c.LogLevel)); e != nil {
		return c, fmt.Errorf("invalid LOG_LEVEL")
	}
	c.LogBodyLimit, err = strconv.Atoi(env("UPSTREAM_LOG_BODY_LIMIT", "4096"))
	if err != nil || c.LogBodyLimit < 1 || c.LogBodyLimit > 65536 {
		return c, fmt.Errorf("invalid UPSTREAM_LOG_BODY_LIMIT")
	}
	c.AlertListPath = env("ALERT_LIST_JSON_POINTER", "/records")
	c.AlertTotalPath = env("ALERT_TOTAL_JSON_POINTER", "/total")
	c.AlertTimezone = env("ALERT_TIMEZONE", "")
	if c.AlertTimezone != "" {
		if _, e := time.LoadLocation(c.AlertTimezone); e != nil {
			return c, fmt.Errorf("invalid ALERT_TIMEZONE")
		}
	}
	c.AlertTimeUnit = env("ALERT_TIME_UNIT", "milliseconds")
	c.MonitorPath = env("OPS_MONITOR_PATH", "/monitor/openapi/v2/ci/getCiLastMetricValue")
	if c.AlertTimeUnit != "milliseconds" && c.AlertTimeUnit != "seconds" {
		return c, fmt.Errorf("invalid ALERT_TIME_UNIT")
	}
	for _, path := range []string{c.AlertListPath, c.AlertTotalPath} {
		if path != "" && path != "$" && !strings.HasPrefix(path, "/") {
			return c, fmt.Errorf("invalid alert JSON pointer")
		}
	}
	c.APIKey = env("OPS_API_KEY", "")
	c.AppKey = env("ITSM_APP_KEY", "")
	c.RelationType = env("CMDB_COMPONENT_RELATION", "")
	c.SystemField = env("ITSM_SYSTEM_FIELD", "")
	c.StartField = env("ITSM_ACTUAL_START_FIELD", "")
	c.EndField = env("ITSM_ACTUAL_END_FIELD", "")
	c.StatusField = env("ITSM_EXECUTION_STATUS_FIELD", "")
	c.DescriptionField = env("ITSM_DESCRIPTION_FIELD", "")
	if err = json.Unmarshal([]byte(env("ITSM_MODEL_TYPES", "{}")), &c.Models); err != nil {
		return c, fmt.Errorf("invalid ITSM_MODEL_TYPES")
	}
	for id, kind := range c.Models {
		if id == "" || (kind != "change" && kind != "start_stop") {
			return c, fmt.Errorf("invalid ITSM_MODEL_TYPES")
		}
	}
	for _, p := range []struct {
		k string
		d int
		v *int
	}{{"MAX_UPSTREAM_PAGES", 10, &c.MaxPages}, {"MAX_QUERY_DAYS", 7, &c.Days}, {"MAX_RESULTS", 100, &c.MaxResults}, {"HTTP_TIMEOUT_SECONDS", 10, &c.Timeout}, {"MAX_RESPONSE_BYTES", 1048576, &c.MaxBody}, {"MAX_TEXT_LENGTH", 1024, &c.TextLimit}} {
		*p.v, err = strconv.Atoi(env(p.k, strconv.Itoa(p.d)))
		if err != nil || *p.v < 1 || *p.v > 10000000 {
			return c, fmt.Errorf("invalid %s", p.k)
		}
	}
	if c.MaxPages > 100 || c.MaxResults > 100 || c.Days > 365 || c.Timeout > 300 {
		return c, fmt.Errorf("configured query limits exceed supported bounds")
	}
	if c.GinMode != "debug" && c.GinMode != "release" && c.GinMode != "test" {
		return c, fmt.Errorf("invalid GIN_MODE")
	}
	port, e := strconv.Atoi(c.Port)
	if e != nil || port < 1 || port > 65535 {
		return c, fmt.Errorf("invalid PORT")
	}
	if !strings.HasPrefix(c.Path, "/") || c.Path == "/healthz" || strings.ContainsAny(c.Path, "*:? #") {
		return c, fmt.Errorf("invalid MCP_PATH")
	}
	ip := net.ParseIP(c.Addr)
	if ip == nil {
		return c, fmt.Errorf("MCP_LISTEN_ADDR must be an IP address")
	}
	if !ip.IsLoopback() && c.Token == "" {
		return c, fmt.Errorf("MCP_AUTH_TOKEN required for non-loopback listening")
	}
	if s := env("ALLOWED_SYSTEM_IDS", ""); s != "" {
		for _, id := range strings.Split(s, ",") {
			c.Allowed = append(c.Allowed, strings.TrimSpace(id))
		}
	}
	if c.Mode != "mock" && c.Mode != "http" {
		return c, fmt.Errorf("invalid DATA_MODE")
	}
	if c.Mode == "http" {
		u, e := url.Parse(c.BaseURL)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return c, fmt.Errorf("valid OPS_API_BASE_URL required")
		}
		if c.APIKey == "" {
			return c, fmt.Errorf("OPS_API_KEY required in http mode")
		}
		if len(c.Allowed) == 0 {
			return c, fmt.Errorf("ALLOWED_SYSTEM_IDS required in http mode")
		}
		if (c.HeaderName == "") != (c.HeaderValue == "") {
			return c, fmt.Errorf("configure upstream header name and value together")
		}
	}
	return c, nil
}
