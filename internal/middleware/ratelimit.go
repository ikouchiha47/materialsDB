package middleware

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// RateLimitConfig configures per-endpoint rate limits.
type RateLimitConfig struct {
	Rate  rate.Limit // tokens per second
	Burst int        // max burst
}

// ipLimiter tracks a per-IP limiter and its last-seen time.
type ipLimiter struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter is a per-IP token bucket rate limiter.
type RateLimiter struct {
	limiters sync.Map // map[string]*ipLimiter
	config   RateLimitConfig
	done     chan struct{}
}

// NewRateLimiter creates a rate limiter and starts a cleanup goroutine.
func NewRateLimiter(cfg RateLimitConfig) *RateLimiter {
	rl := &RateLimiter{
		config: cfg,
		done:   make(chan struct{}),
	}
	go rl.cleanup()
	return rl
}

// Stop terminates the cleanup goroutine.
func (rl *RateLimiter) Stop() {
	close(rl.done)
}

// Middleware returns an HTTP middleware that enforces rate limits.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractIP(r)
		limiter := rl.getLimiter(ip)

		reservation := limiter.Reserve()
		if !reservation.OK() {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		delay := reservation.Delay()
		if delay > 0 {
			reservation.Cancel()
			retryAfter := int(math.Ceil(delay.Seconds()))
			if retryAfter < 1 {
				retryAfter = 1
			}
			w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
			w.Header().Set("X-RateLimit-Remaining", "0")
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		// Set rate limit headers
		tokens := int(limiter.Tokens())
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", tokens))
		resetTime := time.Now().Add(time.Duration(float64(time.Second) / float64(rl.config.Rate)))
		w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", resetTime.Unix()))

		next.ServeHTTP(w, r)
	})
}

func (rl *RateLimiter) getLimiter(ip string) *rate.Limiter {
	now := time.Now()
	if val, ok := rl.limiters.Load(ip); ok {
		il := val.(*ipLimiter)
		il.lastSeen = now
		return il.limiter
	}
	limiter := rate.NewLimiter(rl.config.Rate, rl.config.Burst)
	il := &ipLimiter{limiter: limiter, lastSeen: now}
	actual, _ := rl.limiters.LoadOrStore(ip, il)
	return actual.(*ipLimiter).limiter
}

// cleanup evicts stale limiters every 5 minutes.
func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-rl.done:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-10 * time.Minute)
			rl.limiters.Range(func(key, val any) bool {
				il := val.(*ipLimiter)
				if il.lastSeen.Before(cutoff) {
					rl.limiters.Delete(key)
				}
				return true
			})
		}
	}
}

// extractIP gets the client IP, trusting X-Forwarded-For (single trusted hop from Fly.io).
func extractIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the first IP (client IP with single trusted proxy)
		for i := 0; i < len(xff); i++ {
			if xff[i] == ',' {
				return xff[:i]
			}
		}
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
