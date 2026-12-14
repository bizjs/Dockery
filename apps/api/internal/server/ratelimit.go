package server

import (
	"net/http"
	"sync"
	"time"

	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

// ipRateLimiter is a lightweight, bounded fixed-window per-IP rate limiter for
// credential-verifying endpoints.
type ipRateLimiter struct {
	limit   int
	window  time.Duration
	maxKeys int

	mu      sync.Mutex
	buckets map[string]rateBucket
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		limit:   limit,
		window:  window,
		maxKeys: 10000,
		buckets: make(map[string]rateBucket),
	}
}

func (l *ipRateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= l.maxKeys {
		for k, b := range l.buckets {
			if !now.Before(b.resetAt) {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) >= l.maxKeys {
			clear(l.buckets)
		}
	}

	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		l.buckets[key] = rateBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	l.buckets[key] = b
	return true
}

func (l *ipRateLimiter) middleware(onlyWhen func(*echo.Context) bool) echo.MiddlewareFunc {
	tooMany := httpapi.NewError(http.StatusTooManyRequests, 42900, "too many requests, please try again later")
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if onlyWhen != nil && !onlyWhen(c) {
				return next(c)
			}
			if !l.allow(c.RealIP(), time.Now()) {
				return tooMany
			}
			return next(c)
		}
	}
}
