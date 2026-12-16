package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"golang.org/x/net/idna"

	"github.com/Hardome/elloria/api-golang/internal/jsstring"
)

type Config struct {
	Environment string
	Address     string
	DatabaseURL string
	ExportKey   string
	Origins     map[string]bool
	Proxies     []netip.Prefix
	LogLevel    slog.Level
	RateMax     int
	RateWindow  time.Duration
}

func LoadEnv() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("не удалось загрузить .env")
	}
	return nil
}

func ParseDatabaseURL(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return "", errors.New("DATABASE_URL должен содержать адрес PostgreSQL")
	}
	return value, nil
}

func Parse(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, fallback string) string {
		if value, ok := lookup(key); ok {
			return value
		}
		return fallback
	}

	environment := get("NODE_ENV", "development")
	if environment != "development" && environment != "test" && environment != "production" {
		return Config{}, invalidConfig("NODE_ENV")
	}
	host := get("HOST", "127.0.0.1")
	if host == "" {
		return Config{}, invalidConfig("HOST")
	}
	port, ok := parseInteger(get("PORT", "5000"))
	if !ok || port < 1 || port > 65535 {
		return Config{}, invalidConfig("PORT")
	}
	databaseURL, err := ParseDatabaseURL(get("DATABASE_URL", ""))
	if err != nil {
		return Config{}, err
	}
	exportKey := jsstring.TrimSpace(get("EXPORT_KEY", ""))
	if exportKey == "" {
		return Config{}, invalidConfig("EXPORT_KEY")
	}
	origins := make(map[string]bool)
	for _, value := range strings.Split(get("CORS_ORIGIN", "http://localhost:3000"), ",") {
		origin := jsstring.TrimSpace(value)
		if !validOrigin(origin) {
			return Config{}, invalidConfig("CORS_ORIGIN")
		}
		origins[origin] = true
	}
	logLevel, ok := map[string]slog.Level{
		"trace": -8, "debug": slog.LevelDebug, "info": slog.LevelInfo,
		"warn": slog.LevelWarn, "error": slog.LevelError, "fatal": 12, "silent": 127,
	}[get("LOG_LEVEL", "info")]
	if !ok {
		return Config{}, invalidConfig("LOG_LEVEL")
	}
	var proxies []netip.Prefix
	for _, value := range strings.Split(get("TRUST_PROXY", ""), ",") {
		value = jsstring.TrimSpace(value)
		if value == "" {
			continue
		}
		if address, err := netip.ParseAddr(value); err == nil && address.Zone() == "" {
			proxies = append(proxies, netip.PrefixFrom(address, address.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return Config{}, invalidConfig("TRUST_PROXY")
		}
		proxies = append(proxies, prefix.Masked())
	}
	rateMax, ok := parseInteger(get("RATE_LIMIT_MAX", "100"))
	if !ok || rateMax < 1 {
		return Config{}, invalidConfig("RATE_LIMIT_MAX")
	}
	rateWindow, ok := parseRateWindow(get("RATE_LIMIT_TIME_WINDOW", "1 minute"))
	if !ok {
		return Config{}, invalidConfig("RATE_LIMIT_TIME_WINDOW")
	}
	return Config{
		Environment: environment, Address: net.JoinHostPort(host, strconv.Itoa(port)),
		DatabaseURL: databaseURL, ExportKey: exportKey, Origins: origins, Proxies: proxies,
		LogLevel: logLevel, RateMax: rateMax, RateWindow: rateWindow,
	}, nil
}

func invalidConfig(key string) error {
	return fmt.Errorf("некорректное значение %s", key)
}

func parseInteger(value string) (int, bool) {
	value = jsstring.TrimSpace(value)
	if len(value) > 2 && value[0] == '0' && strings.ContainsRune("xXbBoO", rune(value[1])) {
		if strings.ContainsRune(value, '_') {
			return 0, false
		}
		number, err := strconv.ParseUint(value, 0, 53)
		return int(number), err == nil && number <= uint64(math.MaxInt)
	}
	if strings.ContainsAny(value, "xX_") {
		return 0, false
	}
	number, err := strconv.ParseFloat(value, 64)
	return int(number), err == nil && number == math.Trunc(number) &&
		math.Abs(number) <= float64(min(math.MaxInt, 1<<53-1))
}

func validOrigin(value string) bool {
	origin, err := url.Parse(value)
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Hostname() == "" {
		return false
	}
	host := origin.Hostname()
	if address, err := netip.ParseAddr(host); err == nil && address.Is6() {
		host = "[" + address.String() + "]"
	} else {
		host, err = idna.Lookup.ToASCII(strings.ToLower(host))
		if err != nil {
			return false
		}
	}
	if port := origin.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return false
		}
		if !(origin.Scheme == "http" && number == 80 || origin.Scheme == "https" && number == 443) {
			host += ":" + strconv.FormatUint(number, 10)
		}
	}
	return value == origin.Scheme+"://"+host
}

var rateWindowPattern = regexp.MustCompile(`^([0-9]+) (second|minute|hour)s?$`)

func parseRateWindow(value string) (time.Duration, bool) {
	match := rateWindowPattern.FindStringSubmatch(value)
	if match == nil {
		return 0, false
	}
	unit := map[string]time.Duration{"second": time.Second, "minute": time.Minute, "hour": time.Hour}[match[2]]
	number, err := strconv.ParseUint(match[1], 10, 64)
	return time.Duration(number) * unit, err == nil && number <= uint64(math.MaxInt64/int64(unit))
}
