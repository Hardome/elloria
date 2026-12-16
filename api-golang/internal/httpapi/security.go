package httpapi

import (
	"container/list"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (server *Handler) applyCORS(w http.ResponseWriter, req *http.Request) bool {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Add("Vary", "Origin")
	origin := req.Header.Get("Origin")
	if server.cfg.Origins[origin] {
		header.Set("Access-Control-Allow-Origin", origin)
	}
	if req.Method != http.MethodOptions {
		return false
	}
	if origin == "" || req.Header.Get("Access-Control-Request-Method") == "" {
		writeBytes(w, 400, "text/plain", []byte("Invalid Preflight Request"))
		return true
	}
	header.Add("Vary", "Access-Control-Request-Headers")
	header.Set("Access-Control-Allow-Methods", "GET,HEAD,POST")
	if requested := req.Header.Get("Access-Control-Request-Headers"); requested != "" {
		header.Set("Access-Control-Allow-Headers", requested)
	}
	header.Set("Content-Length", "0")
	w.WriteHeader(204)
	return true
}

func setSecurityHeaders(header http.Header, production bool) {
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Origin-Agent-Cluster", "?1")
	header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-DNS-Prefetch-Control", "off")
	header.Set("X-Download-Options", "noopen")
	header.Set("X-Frame-Options", "SAMEORIGIN")
	header.Set("X-Permitted-Cross-Domain-Policies", "none")
	header.Set("X-XSS-Protection", "0")
	if production {
		header.Set("Content-Security-Policy", "default-src 'self';base-uri 'self';font-src 'self' https: data:;"+
			"form-action 'self';frame-ancestors 'self';img-src 'self' data:;object-src 'none';script-src 'self';"+
			"script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests")
	}
}

func clientIP(req *http.Request, trusted []netip.Prefix) netip.Addr {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	remote, _ := netip.ParseAddr(host)
	remote = remote.WithZone("").Unmap()
	forwarded := strings.Split(strings.Join(req.Header.Values("X-Forwarded-For"), ","), ",")
	for index := len(forwarded) - 1; index >= 0 && trustedProxy(remote, trusted); index-- {
		value := strings.TrimSpace(forwarded[index])
		if value == "" {
			continue
		}
		address, err := netip.ParseAddr(value)
		if err != nil || address.Zone() != "" {
			break
		}
		remote = address.Unmap()
	}
	return remote
}

func trustedProxy(address netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(address) || (address.Is4() && prefix.Contains(netip.AddrFrom16(address.As16()))) {
			return true
		}
	}
	return false
}

type rateEntry struct {
	ip      netip.Addr
	expires time.Time
	count   int
}

type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	recent *list.List
	byIP   map[netip.Addr]*list.Element
}

func newRateLimiter(maximum int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		max: maximum, window: window, recent: list.New(), byIP: make(map[netip.Addr]*list.Element),
	}
}

func (limiter *rateLimiter) allow(header http.Header, ip netip.Addr, now time.Time) bool {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	const capacity = 5000
	node := limiter.byIP[ip]
	if node == nil {
		if limiter.recent.Len() >= capacity {
			last := limiter.recent.Back()
			delete(limiter.byIP, last.Value.(*rateEntry).ip)
			limiter.recent.Remove(last)
		}
		node = limiter.recent.PushFront(&rateEntry{ip: ip, expires: now.Add(limiter.window)})
		limiter.byIP[ip] = node
	}
	limiter.recent.MoveToFront(node)
	entry := node.Value.(*rateEntry)
	if !now.Before(entry.expires) {
		entry.count = 0
		entry.expires = now.Add(limiter.window)
	}
	allowed := entry.count < limiter.max
	if allowed {
		entry.count++
	}
	ttl := entry.expires.Sub(now)
	seconds := ttl / time.Second
	if ttl%time.Second != 0 {
		seconds++
	}
	reset := strconv.FormatInt(int64(seconds), 10)
	header.Set("X-RateLimit-Limit", strconv.Itoa(limiter.max))
	header.Set("X-RateLimit-Remaining", strconv.Itoa(limiter.max-entry.count))
	header.Set("X-RateLimit-Reset", reset)
	if !allowed {
		header.Set("Retry-After", reset)
	}
	return allowed
}
