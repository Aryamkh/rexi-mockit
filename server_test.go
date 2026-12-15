package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestApp(t *testing.T, logBuf *bytes.Buffer) *App {
	t.Helper()
	cfg, err := LoadConfig("config.json")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return NewApp(cfg, slog.New(slog.NewJSONHandler(logBuf, nil)))
}

func doRequest(t *testing.T, app *App, method, target string, headers map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestDefaultResponseEchoesRequestWith200(t *testing.T) {
	var logs bytes.Buffer
	app := newTestApp(t, &logs)

	rec := doRequest(t, app, "POST", "http://example.test/hello?foo=bar&foo=baz",
		map[string]string{"Content-Type": "application/json", "X_headers_example": "not-miow"},
		`{"hello":"world"}`)

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}

	var echo map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &echo); err != nil {
		t.Fatalf("response is not JSON: %v; body=%s", err, rec.Body.String())
	}
	if echo["method"] != "POST" || echo["path"] != "/hello" {
		t.Fatalf("unexpected echo: %#v", echo)
	}
	query := echo["query"].(map[string]any)
	if vals := query["foo"].([]any); len(vals) != 2 || vals[0] != "bar" || vals[1] != "baz" {
		t.Fatalf("unexpected query echo: %#v", query)
	}
	headers := echo["headers"].(map[string]any)
	if headers["X_headers_example"] != "not-miow" {
		t.Fatalf("unexpected header echo: %#v", headers)
	}
	jsonBody := echo["json"].(map[string]any)
	if jsonBody["hello"] != "world" {
		t.Fatalf("unexpected JSON echo: %#v", jsonBody)
	}
	if !strings.Contains(logs.String(), `"msg":"request"`) {
		t.Fatalf("expected request log, got: %s", logs.String())
	}
}

func TestHeaderRuleReturns403AndCustomText(t *testing.T) {
	var logs bytes.Buffer
	app := newTestApp(t, &logs)

	rec := doRequest(t, app, "GET", "http://example.test/anything",
		map[string]string{"x_headers_example": "miow"}, "")

	if rec.Code != 403 {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := rec.Body.String(); got != "sum custom log as a response text" {
		t.Fatalf("body = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content-type = %q", ct)
	}
	logText := logs.String()
	if !strings.Contains(logText, `"msg":"sum custom log as a response text"`) {
		t.Fatalf("custom log missing: %s", logText)
	}
	if !strings.Contains(logText, `"rule":"header-x-headers-example-miow"`) {
		t.Fatalf("rule name missing from log: %s", logText)
	}
	if !strings.Contains(logText, `"status":403`) {
		t.Fatalf("403 missing from log: %s", logText)
	}
}

func TestPathRuleReturns500AndLogsMiow(t *testing.T) {
	var logs bytes.Buffer
	app := newTestApp(t, &logs)

	rec := doRequest(t, app, "GET", "http://example.test/api/v1/test?x=1", nil, "")

	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := rec.Body.String(); got != "Miow" {
		t.Fatalf("body = %q", got)
	}
	logText := logs.String()
	if !strings.Contains(logText, `"msg":"Miow"`) {
		t.Fatalf("Miow log missing: %s", logText)
	}
	if !strings.Contains(logText, `"rule":"route-api-v1-test"`) {
		t.Fatalf("rule name missing: %s", logText)
	}
}

func TestHeaderRuleHasPriorityWhenBothMatch(t *testing.T) {
	var logs bytes.Buffer
	app := newTestApp(t, &logs)

	rec := doRequest(t, app, "GET", "http://example.test/api/v1/test",
		map[string]string{"X_headers_example": "miow"}, "")

	if rec.Code != 403 {
		t.Fatalf("status = %d, want 403 (first matching rule wins)", rec.Code)
	}
}

func TestUnmatchedAndWrongHeaderValueReturn200(t *testing.T) {
	var logs bytes.Buffer
	app := newTestApp(t, &logs)

	for _, tc := range []struct {
		name   string
		target string
		header string
	}{
		{name: "no header", target: "/api/v1/test/"},
		{name: "wrong value", target: "/anything", header: "nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{}
			if tc.header != "" {
				headers["X_headers_example"] = tc.header
			}
			rec := doRequest(t, app, "GET", "http://example.test"+tc.target, headers, "")
			if rec.Code != 200 {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
		})
	}
}

func TestRuleMatchRequiresAllConditions(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"rules": [{
			"name": "specific",
			"match": {
				"path": "/typed",
				"method": "post",
				"query": {"mode": "strict"},
				"headers": {"X-Test": "yes"}
			},
			"response": {"status": 202, "body": "accepted"}
		}]
	}`))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	var logs bytes.Buffer
	app := NewApp(cfg, slog.New(slog.NewJSONHandler(&logs, nil)))

	goodHeaders := map[string]string{"X-Test": "yes"}
	rec := doRequest(t, app, "POST", "http://example.test/typed?mode=strict", goodHeaders, "")
	if rec.Code != 202 || rec.Body.String() != "accepted" {
		t.Fatalf("matching request: status=%d body=%q", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, app, "GET", "http://example.test/typed?mode=strict", goodHeaders, "")
	if rec.Code != 200 {
		t.Fatalf("wrong method should fall through to echo, got %d", rec.Code)
	}
	rec = doRequest(t, app, "POST", "http://example.test/typed?mode=other", goodHeaders, "")
	if rec.Code != 200 {
		t.Fatalf("wrong query should fall through to echo, got %d", rec.Code)
	}
	rec = doRequest(t, app, "POST", "http://example.test/typed?mode=strict", map[string]string{"X-Test": "no"}, "")
	if rec.Code != 200 {
		t.Fatalf("wrong header should fall through to echo, got %d", rec.Code)
	}
}

func TestLogRequestsCanBeDisabledButCustomLogStillPrints(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"log_requests": false,
		"rules": [{
			"match": {"path": "/log"},
			"response": {"status": 418},
			"log": "teapot"
		}]
	}`))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	var logs bytes.Buffer
	app := NewApp(cfg, slog.New(slog.NewJSONHandler(&logs, nil)))

	rec := doRequest(t, app, "GET", "http://example.test/log", nil, "")
	if rec.Code != 418 {
		t.Fatalf("status = %d", rec.Code)
	}
	logText := logs.String()
	if strings.Contains(logText, `"msg":"request"`) {
		t.Fatalf("request log should be disabled: %s", logText)
	}
	if !strings.Contains(logText, `"msg":"teapot"`) {
		t.Fatalf("custom log should still print: %s", logText)
	}
}
