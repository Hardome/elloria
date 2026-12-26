package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	cfg := testConfig(t, map[string]string{
		"NODE_ENV":    "development",
		"EXPORT_KEY":  "  export  ",
		"CORS_ORIGIN": "http://localhost:3000, https://elloria.ru",
		"TRUST_PROXY": "172.30.0.0/24, ::1",
		"LOG_LEVEL":   "debug",
	})

	if cfg.Address != "127.0.0.1:5000" || cfg.ExportKey != "export" ||
		cfg.RateMax != 100 || cfg.RateWindow != time.Minute || cfg.LogLevel != slog.LevelDebug {
		t.Fatal("invalid environment defaults")
	}

	if !reflect.DeepEqual(cfg.Origins, map[string]bool{"http://localhost:3000": true, "https://elloria.ru": true}) ||
		len(cfg.Proxies) != 2 || cfg.Proxies[0].String() != "172.30.0.0/24" || cfg.Proxies[1].String() != "::1/128" {
		t.Fatal("invalid origins or trusted proxies")
	}
}

func TestInvalidConfig(t *testing.T) {
	for key, bad := range map[string]string{
		"DATABASE_URL":           "https://localhost",
		"EXPORT_KEY":             "   ",
		"PORT":                   "70000",
		"CORS_ORIGIN":            "https://elloria.ru/path",
		"TRUST_PROXY":            "127.0.0.1/99",
		"RATE_LIMIT_TIME_WINDOW": "invalid",
		"RATE_LIMIT_MAX":         "0",
		"NODE_ENV":               "invalid",
		"LOG_LEVEL":              "invalid",
		"HOST":                   "",
	} {
		t.Run(key, func(t *testing.T) {
			_, err := Parse(func(name string) (string, bool) {
				if name == key {
					return bad, true
				}

				source := map[string]string{"DATABASE_URL": "postgresql://localhost/test", "EXPORT_KEY": "local-export-test-key"}
				value, ok := source[name]

				return value, ok
			})

			if err == nil {
				t.Fatal("invalid value was accepted")
			}
		})
	}
}

func TestNonDecimalPort(t *testing.T) {
	for _, port := range []string{"0x1388", "5e3", "5000.0"} {
		_, err := Parse(func(key string) (string, bool) {
			return port, key == "PORT"
		})

		if err == nil || !strings.Contains(err.Error(), "PORT") {
			t.Fatalf("PORT %q: %v", port, err)
		}
	}
}

func testConfig(t *testing.T, values map[string]string) Config {
	t.Helper()

	source := map[string]string{
		"NODE_ENV":     "test",
		"EXPORT_KEY":   "local-export-test-key",
		"DATABASE_URL": "postgres://localhost:1/test",
	}

	for key, value := range values {
		source[key] = value
	}

	cfg, err := Parse(func(key string) (string, bool) {
		value, ok := source[key]
		return value, ok
	})
	if err != nil {
		t.Fatal(err)
	}

	return cfg
}
