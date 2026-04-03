package main

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const (
	// globalRateLimit is the maximum requests per second across all clients.
	globalRateLimit = 200
	globalBurst     = 300

	// perIPRate is the token-bucket refill rate per client IP.
	perIPRate  = 10
	perIPBurst = 20

	// ipCleanupInterval controls how often stale per-IP limiters are removed.
	ipCleanupInterval = 5 * time.Minute
	// ipIdleTimeout is how long a per-IP limiter must be unused before eviction.
	ipIdleTimeout = 10 * time.Minute
)

type ipEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	entries map[string]*ipEntry
	r       rate.Limit
	burst   int
}

func newIPRateLimiter(r rate.Limit, burst int) *ipRateLimiter {
	rl := &ipRateLimiter{
		entries: make(map[string]*ipEntry),
		r:       r,
		burst:   burst,
	}
	go rl.cleanup()
	return rl
}

func (rl *ipRateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	e, ok := rl.entries[ip]
	if !ok {
		e = &ipEntry{limiter: rate.NewLimiter(rl.r, rl.burst)}
		rl.entries[ip] = e
	}
	e.lastSeen = time.Now()
	allow := e.limiter.Allow()
	rl.mu.Unlock()
	return allow
}

func (rl *ipRateLimiter) cleanup() {
	ticker := time.NewTicker(ipCleanupInterval)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-ipIdleTimeout)
		rl.mu.Lock()
		for ip, e := range rl.entries {
			if e.lastSeen.Before(cutoff) {
				delete(rl.entries, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// rateLimitMiddleware returns a Gin middleware enforcing a shared global limiter
// and a per-client-IP token-bucket limiter. Exceeding either returns 429.
func rateLimitMiddleware() gin.HandlerFunc {
	global := rate.NewLimiter(globalRateLimit, globalBurst)
	perIP := newIPRateLimiter(perIPRate, perIPBurst)

	return func(c *gin.Context) {
		if !global.Allow() {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "server is busy, please retry later",
			})
			return
		}
		ip := c.ClientIP()
		if !perIP.allow(ip) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "rate limit exceeded",
			})
			return
		}
		c.Next()
	}
}
