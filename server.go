package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
)

// maxBodyBytes bounds how much of a request body the echo server will read.
const maxBodyBytes = 1 << 20

// App is the HTTP handler for rexi-mockit.
type App struct {
	cfg         *Config
	logger      *slog.Logger
	hostname    string
	logRequests bool
}

// NewApp builds an echo/mock handler from a validated Config.
func NewApp(cfg *Config, logger *slog.Logger) *App {
	if logger == nil {
		logger = slog.Default()
	}
	logRequests := true
	if cfg.LogRequests != nil {
		logRequests = *cfg.LogRequests
	}
	hostname, _ := os.Hostname()
	return &App{
		cfg:         cfg,
		logger:      logger,
		hostname:    hostname,
		logRequests: logRequests,
	}
}

// ServeHTTP implements http.Handler. A matching rule is applied first; when no
// rule matches, it echoes the request as JSON with the default status.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	body, err := readBody(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		a.logger.Warn("request body rejected", "method", r.Method, "path", r.URL.Path, "error", err)
		return
	}

	rule := a.firstMatch(r)
	status := a.cfg.DefaultStatus
	contentType := "application/json; charset=utf-8"
	responseBody := a.echoJSON(r, body)
	var responseHeaders map[string]string
	var customLog, ruleName string

	if rule != nil {
		status = rule.Response.Status
		responseHeaders = rule.Response.Headers
		customLog = rule.Log
		ruleName = rule.Name
		if rule.Response.Echo {
			contentType = "application/json; charset=utf-8"
		} else {
			responseBody = []byte(rule.Response.Body)
			contentType = ""
			if len(responseBody) > 0 {
				contentType = "text/plain; charset=utf-8"
			}
		}
	}

	headers := w.Header()
	for name, value := range a.cfg.DefaultHeaders {
		headers.Set(name, value)
	}
	for name, value := range responseHeaders {
		headers.Set(name, value)
	}
	if headers.Get("Content-Type") == "" && contentType != "" {
		headers.Set("Content-Type", contentType)
	}

	w.WriteHeader(status)
	if status != http.StatusNoContent && status != http.StatusNotModified && len(responseBody) > 0 {
		_, _ = w.Write(responseBody)
	}

	requestAttrs := []any{
		"method", r.Method,
		"path", r.URL.Path,
		"status", status,
		"duration_ms", time.Since(started).Milliseconds(),
		"remote_addr", r.RemoteAddr,
	}
	if ruleName != "" {
		requestAttrs = append(requestAttrs, "rule", ruleName)
	}
	if a.logRequests {
		allAttrs := append([]any{}, requestAttrs...)
		allAttrs = append(allAttrs, "query", r.URL.RawQuery, "headers", r.Header, "body", body)
		a.logger.Info("request", allAttrs...)
	}
	if customLog != "" {
		logAttrs := append([]any{}, requestAttrs...)
		logAttrs = append(logAttrs, "custom_log", customLog)
		a.logger.Info(customLog, logAttrs...)
	}
}

func readBody(r *http.Request) (string, error) {
	limited := io.LimitReader(r.Body, maxBodyBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return "", fmt.Errorf("read request body: %w", err)
	}
	if len(data) > maxBodyBytes {
		return "", fmt.Errorf("request body exceeds %d bytes", maxBodyBytes)
	}
	return string(data), nil
}

func (a *App) firstMatch(r *http.Request) *Rule {
	for i := range a.cfg.Rules {
		if matchRule(&a.cfg.Rules[i], r) {
			return &a.cfg.Rules[i]
		}
	}
	return nil
}

func matchRule(rule *Rule, r *http.Request) bool {
	m := rule.Match

	if m.Path != "" && r.URL.Path != m.Path {
		return false
	}
	if m.Method != "" && r.Method != m.Method {
		return false
	}
	for name, want := range m.Headers {
		matched := false
		for _, got := range r.Header.Values(name) {
			if got == want {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for name, want := range m.Query {
		matched := false
		for _, got := range r.URL.Query()[name] {
			if got == want {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (a *App) echoJSON(r *http.Request, body string) []byte {
	headers := make(map[string]string, len(r.Header))
	for name, values := range r.Header {
		headers[name] = strings.Join(values, ", ")
	}
	cookies := map[string]string{}
	for _, cookie := range r.Cookies() {
		cookies[cookie.Name] = cookie.Value
	}

	protocol := "http"
	if r.TLS != nil {
		protocol = "https"
	}

	payload := map[string]any{
		"method":      r.Method,
		"path":        r.URL.Path,
		"url":         r.RequestURI,
		"headers":     headers,
		"query":       r.URL.Query(),
		"body":        body,
		"cookies":     cookies,
		"host":        r.Host,
		"hostname":    a.hostname,
		"httpVersion": fmt.Sprintf("%d.%d", r.ProtoMajor, r.ProtoMinor),
		"protocol":    protocol,
		"remoteAddr":  r.RemoteAddr,
		"xhr":         strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest"),
		"os":          map[string]string{"hostname": a.hostname},
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil &&
		(mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")) {
		var decoded any
		if json.Unmarshal([]byte(body), &decoded) == nil {
			payload["json"] = decoded
		}
	}

	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return out
}
