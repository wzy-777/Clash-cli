package ipquality

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	DefaultMaxAge   = 72 * time.Hour
	DefaultCooldown = 5 * time.Minute
	DefaultTimeout  = 8 * time.Second
)

type cachedQuality struct {
	quality   Quality
	checkedAt time.Time
}

type cachedFailure struct {
	failures []Failure
	until    time.Time
}

type Cache struct {
	mu       sync.Mutex
	maxAge   time.Duration
	cooldown time.Duration
	get      GetFunc
	clock    func() time.Time
	entries  map[string]cachedQuality
	failures map[string]cachedFailure
}

func NewCache() *Cache {
	return &Cache{
		maxAge:   DefaultMaxAge,
		cooldown: DefaultCooldown,
		get:      DefaultGet,
		clock:    time.Now,
		entries:  map[string]cachedQuality{},
		failures: map[string]cachedFailure{},
	}
}

func (c *Cache) Lookup(ctx context.Context, ip string) (*Quality, error) {
	if c == nil {
		return Lookup(ctx, ip, DefaultGet)
	}
	now := c.clock()
	c.mu.Lock()
	if entry, ok := c.entries[ip]; ok {
		if now.Sub(entry.checkedAt) <= c.maxAge {
			quality := entry.quality
			c.mu.Unlock()
			return &quality, nil
		}
		delete(c.entries, ip)
	}
	if failure, ok := c.failures[ip]; ok {
		if now.Before(failure.until) {
			cooldown := &CooldownError{
				RetryAt:  failure.until.Format(time.RFC3339),
				Failures: append([]Failure(nil), failure.failures...),
			}
			c.mu.Unlock()
			return nil, cooldown
		}
		delete(c.failures, ip)
	}
	get := c.get
	c.mu.Unlock()

	quality, err := Lookup(ctx, ip, get)
	now = c.clock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		var failureErr *FailureError
		failures := []Failure(nil)
		if errors.As(err, &failureErr) {
			failures = append(failures, failureErr.Failures...)
		}
		c.failures[ip] = cachedFailure{failures: failures, until: now.Add(c.cooldown)}
		return nil, err
	}
	c.entries[ip] = cachedQuality{quality: *quality, checkedAt: now}
	delete(c.failures, ip)
	return quality, nil
}
