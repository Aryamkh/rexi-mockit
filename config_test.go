package main

import (
	"strings"
	"testing"
)

func TestBundledConfig(t *testing.T) {
	cfg, err := LoadConfig("config.json")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Listen != ":8080" || cfg.DefaultStatus != 200 {
		t.Fatalf("unexpected defaults: listen=%q status=%d", cfg.Listen, cfg.DefaultStatus)
	}
	if cfg.LogRequests == nil || !*cfg.LogRequests {
		t.Fatal("expected log_requests to default to true")
	}
	if len(cfg.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(cfg.Rules))
	}

	headerRule := cfg.Rules[0]
	if got := headerRule.Match.Headers["X_headers_example"]; got != "miow" {
		t.Fatalf("header rule value = %q", got)
	}
	if headerRule.Response.Status != 403 {
		t.Fatalf("header rule status = %d", headerRule.Response.Status)
	}
	if headerRule.Response.Body != "sum custom log as a response text" {
		t.Fatalf("header rule body = %q", headerRule.Response.Body)
	}

	pathRule := cfg.Rules[1]
	if pathRule.Match.Path != "/api/v1/test" || pathRule.Response.Status != 500 {
		t.Fatalf("unexpected path rule: %+v", pathRule)
	}
	if pathRule.Log != "Miow" {
		t.Fatalf("path rule log = %q", pathRule.Log)
	}
}

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if cfg.DefaultStatus != 200 {
		t.Fatalf("default_status = %d", cfg.DefaultStatus)
	}
}

func TestParseConfigRejectsUnknownField(t *testing.T) {
	_, err := ParseConfig([]byte(`{"default_stat": 200}`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown field error, got %v", err)
	}
}

func TestParseConfigRejectsInvalidStatus(t *testing.T) {
	_, err := ParseConfig([]byte(`{"default_status": 99}`))
	if err == nil {
		t.Fatal("expected invalid status error")
	}
}

func TestParseConfigRejectsBodyAndEcho(t *testing.T) {
	_, err := ParseConfig([]byte(`{"rules":[{"match":{"path":"/"},"response":{"status":200,"body":"x","echo":true}}]}`))
	if err == nil {
		t.Fatal("expected echo/body conflict error")
	}
}

func TestParseConfigNormalizesListenAndMethod(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{"listen":"8080","rules":[{"match":{"method":"get"},"response":{"status":201}}]}`))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if cfg.Rules[0].Match.Method != "GET" {
		t.Fatalf("method = %q", cfg.Rules[0].Match.Method)
	}
	if cfg.Rules[0].Response.Status != 201 {
		t.Fatalf("status = %d", cfg.Rules[0].Response.Status)
	}
}

func TestParseConfigRejectsInvalidHeaderName(t *testing.T) {
	_, err := ParseConfig([]byte(`{"rules":[{"match":{"headers":{"Bad Name":"x"}},"response":{"status":403}}]}`))
	if err == nil {
		t.Fatal("expected invalid header name error")
	}
}
