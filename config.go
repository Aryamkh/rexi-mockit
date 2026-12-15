package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Config is the schema of config.json.
type Config struct {
	Listen         string            `json:"listen,omitempty"`
	DefaultStatus  int               `json:"default_status,omitempty"`
	DefaultHeaders map[string]string `json:"default_headers,omitempty"`
	LogRequests    *bool             `json:"log_requests,omitempty"`
	Rules          []Rule            `json:"rules"`
}

// Rule describes a mock response. Rules are evaluated in order and the first
// one whose conditions all match wins.
type Rule struct {
	Name     string   `json:"name,omitempty"`
	Match    Match    `json:"match"`
	Response Response `json:"response"`
	Log      string   `json:"log,omitempty"`
}

// Match is a set of conditions. All configured conditions must match.
type Match struct {
	Path    string            `json:"path,omitempty"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
}

// Response is the response produced by a matching rule.
//
// Body is sent as text. Setting Echo to true instead returns the standard
// request echo JSON document with the configured status code and headers.
type Response struct {
	Status  int               `json:"status,omitempty"`
	Body    string            `json:"body,omitempty"`
	Echo    bool              `json:"echo,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// LoadConfig reads and validates a config.json file.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// ParseConfig parses and validates config.json bytes. Unknown fields are
// rejected so typos in configuration do not silently do nothing.
func ParseConfig(data []byte) (*Config, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("config must contain exactly one JSON object")
		}
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := cfg.normalizeAndValidate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) normalizeAndValidate() error {
	if c.DefaultStatus == 0 {
		c.DefaultStatus = http.StatusOK
	}
	if err := validateStatus("default_status", c.DefaultStatus); err != nil {
		return err
	}

	listen, err := normalizeListen(c.Listen)
	if err != nil {
		return err
	}
	c.Listen = listen

	if err := validateHeaders("default_headers", c.DefaultHeaders); err != nil {
		return err
	}

	for i := range c.Rules {
		r := &c.Rules[i]
		if r.Name == "" {
			r.Name = fmt.Sprintf("rule-%d", i+1)
		}
		r.Match.Method = strings.ToUpper(strings.TrimSpace(r.Match.Method))
		if r.Response.Status == 0 {
			r.Response.Status = c.DefaultStatus
		}
		if err := validateStatus(fmt.Sprintf("rules[%d].response.status", i), r.Response.Status); err != nil {
			return err
		}
		if r.Response.Echo && r.Response.Body != "" {
			return fmt.Errorf("rules[%d]: response.echo and response.body are mutually exclusive", i)
		}
		if r.Match.Path != "" && !strings.HasPrefix(r.Match.Path, "/") {
			return fmt.Errorf("rules[%d].match.path must start with /", i)
		}
		if r.Match.Method != "" && !validHeaderToken(r.Match.Method) {
			return fmt.Errorf("rules[%d].match.method is not a valid HTTP method", i)
		}
		if err := validateHeaders(fmt.Sprintf("rules[%d].match.headers", i), r.Match.Headers); err != nil {
			return err
		}
		if err := validateHeaders(fmt.Sprintf("rules[%d].response.headers", i), r.Response.Headers); err != nil {
			return err
		}
		for name := range r.Match.Query {
			if name == "" {
				return fmt.Errorf("rules[%d].match.query contains an empty parameter name", i)
			}
		}
	}

	return nil
}

func validateStatus(field string, status int) error {
	if status < 200 || status > 599 {
		return fmt.Errorf("%s must be between 200 and 599 (got %d)", field, status)
	}
	return nil
}

func normalizeListen(listen string) (string, error) {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		listen = ":8080"
	}
	if !strings.Contains(listen, ":") {
		listen = ":" + listen
	}
	host, portText, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("listen: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("listen: invalid port %q", portText)
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func validateHeaders(field string, headers map[string]string) error {
	for name, value := range headers {
		if !validHeaderToken(name) {
			return fmt.Errorf("%s contains invalid header name %q", field, name)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%s[%q] contains a newline", field, name)
		}
	}
	return nil
}

// validHeaderToken reports whether s is a non-empty RFC 9110 token.
func validHeaderToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			continue
		}
		return false
	}
	return true
}
