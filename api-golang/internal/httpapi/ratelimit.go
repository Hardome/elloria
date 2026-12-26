package httpapi

import (
	"container/list"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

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
		max:    maximum,
		window: window,
		recent: list.New(),
		byIP:   make(map[netip.Addr]*list.Element),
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
