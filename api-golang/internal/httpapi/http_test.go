package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Hardome/elloria/api-golang/internal/config"
	"github.com/Hardome/elloria/api-golang/internal/contacts"
)

const (
	testContact = `{"name":"Иван","phone":"+7 (999) 123-45-67"}`
	testKey     = "local-export-test-key"
	contract    = "../../../contracts/openapi.yaml"
)

func testAPIConfig(t *testing.T, repo contactStore, values map[string]string, log io.Writer) *Handler {
	t.Helper()

	logger := slog.New(slog.NewJSONHandler(log, nil))
	source := map[string]string{
		"NODE_ENV":     "test",
		"EXPORT_KEY":   testKey,
		"DATABASE_URL": "postgres://localhost:1/test",
	}

	for key, value := range values {
		source[key] = value
	}

	cfg, err := config.Parse(func(key string) (string, bool) {
		value, ok := source[key]
		return value, ok
	})
	if err != nil {
		t.Fatal(err)
	}

	handler, err := New(cfg, repo, logger, contract)
	if err != nil {
		t.Fatal(err)
	}

	return handler
}

type unavailableContacts struct{}

func (unavailableContacts) Ready(context.Context) error { return errors.New("private-db-error") }

func (unavailableContacts) Create(context.Context, contacts.Input) (contacts.Row, error) {
	return contacts.Row{}, errors.New("private-db-error")
}

func (unavailableContacts) ExportUpperBound(context.Context) (int32, error) {
	return 0, errors.New("private-db-error")
}

func (unavailableContacts) ExportBatch(context.Context, int32, int32) ([]contacts.Row, error) {
	return nil, errors.New("private-db-error")
}

func request(handler http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))

	for i := 0; i < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}

	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	return resp
}

func requireStatus(t *testing.T, resp *httptest.ResponseRecorder, status int) {
	t.Helper()

	if resp.Code != status {
		t.Fatalf("status = %d, want %d; body = %q", resp.Code, status, resp.Body.String())
	}
}

func requireError(t *testing.T, resp *httptest.ResponseRecorder, status int, code string) apiError {
	t.Helper()

	requireStatus(t, resp, status)

	var body apiError
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil || body.Code != code || body.Message == "" || body.Error == "" {
		t.Fatalf("invalid error response: %q, want %q", resp.Body.String(), code)
	}

	return body
}

func TestContactNameLimit(t *testing.T) {
	name := strings.Repeat("😀", 255)
	fields := map[string]json.RawMessage{
		"name":  json.RawMessage(`"` + name + `"`),
		"phone": json.RawMessage(`"+7 (999) 123-45-67"`),
	}

	input, issues := validateContact(fields)
	if len(issues) != 0 || input.Name != name {
		t.Fatalf("valid 255-character name: %v", issues)
	}
}

func TestHTTPValidation(t *testing.T) {
	handler := testAPIConfig(t, unavailableContacts{}, nil, io.Discard)

	for _, tt := range []struct {
		name        string
		body        string
		contentType string
		status      int
		code        string
		detail      string
	}{
		{"missing fields", `{}`, "application/json", 400, "invalid_request", "body.name"},
		{"blank name", `{"name":"  ","phone":"+7 (999) 123-45-67"}`, "application/json", 400, "invalid_request", "body.name"},
		{"name too long", `{"name":"` + strings.Repeat("x", 256) + `","phone":"+7 (999) 123-45-67"}`, "application/json", 400, "invalid_request", "body.name"},
		{"Unicode above limit", `{"name":"` + strings.Repeat("😀", 256) + `","phone":"+7 (999) 123-45-67"}`, "application/json", 400, "invalid_request", "body.name"},
		{"spaces count towards limit", `{"name":" ` + strings.Repeat("a", 255) + `","phone":"+7 (999) 123-45-67"}`, "application/json", 400, "invalid_request", "body.name"},
		{"null phone", `{"name":"Иван","phone":null}`, "application/json", 400, "invalid_request", "body.phone"},
		{"bad phone", `{"name":"Иван","phone":"89991234567"}`, "application/json", 400, "invalid_request", "body.phone"},
		{"extra field", `{"name":"Иван","phone":"+7 (999) 123-45-67","createdAt":"2000-01-01"}`, "application/json", 400, "invalid_request", "body"},
		{"wrong case", `{"Name":"Иван","phone":"+7 (999) 123-45-67"}`, "application/json", 400, "invalid_request", "body.name"},
		{"array", `[]`, "application/json", 400, "invalid_request", ""},
		{"malformed JSON", `{`, "application/json", 400, "invalid_request", ""},
		{"empty JSON", "", "application/json", 400, "invalid_request", ""},
		{"trailing data", testContact + ` {}`, "application/json", 400, "invalid_request", ""},
		{"plain text", "name=test", "text/plain", 415, "unsupported_media_type", ""},
		{"unsupported media", "name=test", "application/xml", 415, "unsupported_media_type", ""},
		{"oversize", strings.Repeat("x", bodyLimit+1), "application/json", 413, "payload_too_large", ""},
		{"valid reaches database", testContact, "application/json; charset=utf-8", 500, "internal_error", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := request(handler, "POST", "/contacts", tt.body, "Content-Type", tt.contentType)
			body := requireError(t, resp, tt.status, tt.code)
			if tt.detail != "" && (len(body.Details) == 0 || body.Details[0].Path != tt.detail) {
				t.Fatalf("details = %+v, want %s", body.Details, tt.detail)
			}
		})
	}

	req := httptest.NewRequest("POST", "/contacts", strings.NewReader(strings.Repeat("x", bodyLimit+1)))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	requireError(t, resp, 413, "payload_too_large")
}

func TestHTTPHealthDocsAndLogs(t *testing.T) {
	var log bytes.Buffer
	handler := testAPIConfig(t, unavailableContacts{}, nil, &log)
	health := request(handler, "GET", "/health", "")
	requireStatus(t, health, 200)

	var healthBody struct {
		Status, Timestamp, Environment string
	}

	if err := json.Unmarshal(health.Body.Bytes(), &healthBody); err != nil ||
		healthBody.Status != "OK" || healthBody.Environment != "test" {
		t.Fatalf("health = %s", health.Body.String())
	}

	if _, err := time.Parse("2006-01-02T15:04:05.000Z", healthBody.Timestamp); err != nil {
		t.Fatal(err)
	}

	requireStatus(t, request(handler, "GET", "/health/live", ""), 200)
	readiness := request(handler, "GET", "/health/ready", "")
	requireStatus(t, readiness, 503)
	if readiness.Body.String() != `{"status":"not_ready"}` {
		t.Fatalf("readiness = %s", readiness.Body.String())
	}

	head := request(handler, "HEAD", "/health/live", "")
	requireStatus(t, head, 200)
	if head.Body.Len() != 0 || head.Header().Get("Content-Length") != "18" {
		t.Fatalf("invalid HEAD: %v, %q", head.Header(), head.Body.String())
	}

	for _, variant := range []struct{ path, match string }{
		{"/documentation", "Swagger UI"},
		{"/documentation/", "Swagger UI"},
		{"/documentation/yaml", "openapi: 3.1.0"},
		{"/documentation/static/swagger-initializer.js", "/documentation/yaml"},
		{"/documentation/static/swagger-ui.css", ".swagger-ui"},
	} {
		resp := request(handler, "GET", variant.path, "")
		requireStatus(t, resp, 200)
		if !strings.Contains(resp.Body.String(), variant.match) {
			t.Errorf("%s missing %q", variant.path, variant.match)
		}
	}

	requireError(t, request(handler, "GET", "/%2Fhealth", ""), 404, "not_found")
	requireError(t, request(handler, "PUT", "/contacts", ""), 404, "not_found")
	requireError(t, request(handler, "GET", "/missing", ""), 404, "not_found")
	requireError(t, request(handler, "GET", "/documentation/json", ""), 404, "not_found")

	production := testAPIConfig(t, unavailableContacts{}, map[string]string{"NODE_ENV": "production"}, &log)
	denied := request(production, "GET", "/documentation", "")
	requireError(t, denied, 404, "not_found")
	requireError(t, request(production, "GET", "/documentation/yaml", ""), 404, "not_found")
	requireError(t, request(production, "GET", "/documentation/static/swagger-ui.css", ""), 404, "not_found")
	if denied.Header().Get("Content-Security-Policy") == "" || health.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("CSP must be applied in production")
	}

	request(production, "GET", "/contacts/export?key=private-query", "",
		"Authorization", "Bearer private-token", "Cookie", "session=private-cookie")
	request(production, "POST", "/contacts", `{"name":"private-name","phone":"private-phone"}`, "Content-Type", "application/json")

	for _, secret := range []string{"private-query", "private-token", "private-cookie", "private-name", "private-phone", "private-db-error"} {
		if strings.Contains(log.String(), secret) {
			t.Fatalf("logs contain sensitive data: %s", secret)
		}
	}

	if !strings.Contains(log.String(), `"path":"/contacts/export"`) {
		t.Fatal("request path was not logged")
	}
}

func TestExportAuthorization(t *testing.T) {
	handler := testAPIConfig(t, unavailableContacts{}, nil, io.Discard)

	for _, query := range []string{"", "?key=", "?key=wrong", "?other=" + testKey} {
		resp := request(handler, "GET", "/contacts/export"+query, "")
		requireError(t, resp, 401, "unauthenticated")
		if resp.Header().Get("Cache-Control") != "no-store" || resp.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("export response lacks privacy headers")
		}
	}

	requireError(t, request(handler, "GET", "/contacts/export?key="+testKey+"&x=%zz", ""), 400, "invalid_request")

	duplicate := request(handler, "GET", "/contacts/export?key="+testKey+"&%6bey=wrong", "")
	err := requireError(t, duplicate, 400, "invalid_request")
	if len(err.Details) != 1 || err.Details[0].Path != "querystring.key" {
		t.Fatalf("duplicate key: %+v", err)
	}

	requireError(t, request(handler, "GET", "/contacts/export?key="+testKey, ""), 500, "internal_error")
}

func TestCORSAndRateLimit(t *testing.T) {
	handler := testAPIConfig(t, unavailableContacts{}, map[string]string{"RATE_LIMIT_MAX": "1"}, io.Discard)
	preflight := request(handler, "OPTIONS", "/contacts", "", "Origin", "http://localhost:3000",
		"Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "Content-Type")
	requireStatus(t, preflight, 204)
	if preflight.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" ||
		preflight.Header().Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Fatalf("CORS headers = %v", preflight.Header())
	}

	denied := request(handler, "GET", "/health", "", "Origin", "https://unknown.example")
	if denied.Header().Get("Access-Control-Allow-Origin") != "" || denied.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("CORS or security headers incorrect: %v", denied.Header())
	}

	requireStatus(t, request(handler, "OPTIONS", "/contacts", ""), 400)
	requireError(t, request(handler, "GET", "/contacts/export", "", "X-Forwarded-For", "192.0.2.1"), 401, "unauthenticated")
	limited := request(handler, "GET", "/contacts/export", "", "X-Forwarded-For", "192.0.2.2")
	requireError(t, limited, 429, "rate_limited")
	if limited.Header().Get("Retry-After") == "" || limited.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("rate limit headers = %v", limited.Header())
	}

	requireStatus(t, request(handler, "GET", "/health/live", ""), 200)
	requireStatus(t, request(handler, "GET", "/health/ready", ""), 503)

	trusted := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("10.0.0.0/8")}
	req := httptest.NewRequest("GET", "/contacts/export", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.99, 198.51.100.10, 10.1.0.7")
	if got := clientIP(req, trusted); got != netip.MustParseAddr("198.51.100.10") {
		t.Fatalf("client IP = %s", got)
	}

	limiter := newRateLimiter(1, time.Second)
	now := time.Now()
	ip := netip.MustParseAddr("127.0.0.1")
	if !limiter.allow(make(http.Header), ip, now) || limiter.allow(make(http.Header), ip, now) ||
		!limiter.allow(make(http.Header), ip, now.Add(time.Second)) {
		t.Fatal("rate limit did not reset after one window")
	}
}
