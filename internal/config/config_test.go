package config

import "testing"

func TestFailClosed(t *testing.T) {
	t.Setenv("MCP_LISTEN_ADDR", "0.0.0.0")
	t.Setenv("MCP_AUTH_TOKEN", "")
	if _, e := Load(); e == nil {
		t.Fatal("unauthenticated external binding")
	}
	t.Setenv("MCP_LISTEN_ADDR", "127.0.0.1")
	t.Setenv("DATA_MODE", "http")
	t.Setenv("OPS_API_BASE_URL", "")
	if _, e := Load(); e == nil {
		t.Fatal("missing upstream configuration")
	}
}

func TestPlatformConfig(t *testing.T) {
	t.Setenv("DATA_MODE", "http")
	t.Setenv("MCP_LISTEN_ADDR", "127.0.0.1")
	t.Setenv("OPS_API_BASE_URL", "https://example.invalid")
	t.Setenv("ALLOWED_SYSTEM_IDS", "SYS001")
	t.Setenv("OPS_API_HEADER_NAME", "")
	t.Setenv("OPS_API_HEADER_VALUE", "")
	t.Setenv("OPS_API_KEY", "")
	if _, e := Load(); e == nil {
		t.Fatal("missing API key")
	}
	t.Setenv("OPS_API_KEY", "synthetic-secret")
	t.Setenv("ITSM_MODEL_TYPES", `{"M1":"change","M2":"start_stop"}`)
	c, e := Load()
	if e != nil || c.Models["M2"] != "start_stop" {
		t.Fatalf("%+v %v", c.Models, e)
	}
	t.Setenv("ITSM_MODEL_TYPES", `{"M1":"execute"}`)
	if _, e := Load(); e == nil {
		t.Fatal("invalid model type")
	}
	t.Setenv("ITSM_MODEL_TYPES", `{}`)
	t.Setenv("MAX_UPSTREAM_PAGES", "101")
	if _, e := Load(); e == nil {
		t.Fatal("unbounded scan")
	}
}

func TestAlertMappingConfig(t *testing.T) {
	t.Setenv("ALERT_LIST_JSON_POINTER", "data.items")
	if _, e := Load(); e == nil {
		t.Fatal("invalid JSON pointer")
	}
	t.Setenv("ALERT_LIST_JSON_POINTER", "/data/items")
	t.Setenv("ALERT_TIME_UNIT", "minutes")
	if _, e := Load(); e == nil {
		t.Fatal("unsupported time unit")
	}
	t.Setenv("ALERT_TIME_UNIT", "milliseconds")
	c, e := Load()
	if e != nil || c.AlertListPath != "/data/items" {
		t.Fatalf("%v", e)
	}
}

func TestAlertTimezone(t *testing.T) {
	t.Setenv("ALERT_TIMEZONE", "invalid-zone")
	if _, e := Load(); e == nil {
		t.Fatal("invalid timezone accepted")
	}
	t.Setenv("ALERT_TIMEZONE", "Asia/Shanghai")
	if _, e := Load(); e != nil {
		t.Fatal(e)
	}
}

func TestLoggingConfig(t *testing.T) {
	for _, key := range []string{"LOG_LEVEL", "UPSTREAM_LOG", "UPSTREAM_LOG_BODY_LIMIT"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "invalid")
			if _, e := Load(); e == nil {
				t.Fatal("invalid logging configuration accepted")
			}
		})
	}
}
