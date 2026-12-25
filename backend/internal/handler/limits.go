package handler

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimit allows n requests per window per client IP and path, on POSTs to
// the given paths. Over the limit it answers 429 with Retry-After.
//
// ponytail: fixed window, in memory, one process. The map is dropped wholesale
// each window so it can't grow without bound. Move to Redis or Caddy's
// rate_limit module if the API ever runs more than one replica.
func RateLimit(n int, window time.Duration, paths ...string) func(http.Handler) http.Handler {
	limited := make(map[string]bool, len(paths))
	for _, p := range paths {
		limited[p] = true
	}
	var (
		mu    sync.Mutex
		start = time.Now()
		hits  = map[string]int{}
	)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || !limited[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			// RemoteAddr is the client IP once chi's RealIP has run; Caddy sets
			// X-Real-IP itself so a client can't pick its own (docker/Caddyfile).
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			mu.Lock()
			now := time.Now()
			if now.Sub(start) >= window {
				start, hits = now, map[string]int{}
			}
			key := r.URL.Path + " " + ip
			hits[key]++
			over, retry := hits[key] > n, window-now.Sub(start)
			mu.Unlock()
			if over {
				w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
				writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again shortly")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// cooldown lets something run at most once per `every`, across all callers.
type cooldown struct {
	every time.Duration
	mu    sync.Mutex
	last  time.Time
}

func (c *cooldown) take() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.last) < c.every {
		return false
	}
	c.last = time.Now()
	return true
}
