package memorycache

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/go-hypercube/go-hypercube/cache"
)

type entry struct {
	value     string
	expiresAt time.Time // zero = no expiration
}

func (e entry) expired() bool {
	return !e.expiresAt.IsZero() && time.Now().After(e.expiresAt)
}

// Cache is an in-process cache safe for concurrent use. Construct it with New.
// Its owner must call Shutdown to release the background expiration janitor.
// A Cache must not be copied after construction.
type Cache struct {
	// mutex protects items.
	mutex sync.RWMutex
	// items holds cached values and their expiration times.
	items map[string]entry
	// locks stores ownership separately from ordinary cache values.
	locks map[string]lockEntry
	// now is fixed at construction and supplies the lock clock.
	now func() time.Time
	// stop requests janitor termination when closed by Shutdown.
	stop chan struct{}
	// done is closed by the janitor after releasing its ticker.
	done chan struct{}
	// stopOnce ensures concurrent shutdown calls close stop exactly once.
	stopOnce sync.Once
}

var _ cache.Cache = (*Cache)(nil)

// New creates an in-memory cache and starts its expiration janitor.
// The caller owns the cache and must call Shutdown when the janitor is no longer needed.
func New() *Cache {
	return newWithClock(time.Now)
}

// newWithClock initializes the clock before starting the owned janitor.
func newWithClock(now func() time.Time) *Cache {
	c := &Cache{
		items: make(map[string]entry),
		locks: make(map[string]lockEntry),
		now:   now,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
	go c.runJanitor(time.Minute)
	return c
}

// Shutdown requests janitor termination exactly once and waits for it to exit.
// Concurrent and repeated calls are safe. Even a canceled context requests shutdown;
// its error is returned, and a later call can wait for completion independently.
// Shutdown does not clear entries or disable cache operations. Reads still check
// expiration, but expired entries are no longer swept after the janitor exits.
func (c *Cache) Shutdown(ctx context.Context) error {
	c.stopOnce.Do(func() { close(c.stop) })
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// runJanitor owns its ticker and closes done on exit. New starts it once;
// Shutdown closes stop to request termination.
func (c *Cache) runJanitor(interval time.Duration) {
	defer close(c.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
		}
		c.mutex.Lock()
		for key, e := range c.items {
			if e.expired() {
				delete(c.items, key)
			}
		}
		for key, e := range c.locks {
			if !c.now().Before(e.expiresAt) {
				delete(c.locks, key)
			}
		}
		c.mutex.Unlock()
	}
}

func (c *Cache) Get(ctx context.Context, key string) (string, error) {
	c.mutex.RLock()
	defer c.mutex.RUnlock()
	e, found := c.items[key]
	if !found || e.expired() {
		return "", cache.ErrNotFound
	}
	return e.value, nil
}

func (c *Cache) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	if ttl < 0 {
		return cache.ErrInvalidTTL
	}
	var expiresAt time.Time
	if ttl > 0 {
		expiresAt = time.Now().Add(ttl)
	}
	c.mutex.Lock()
	c.items[key] = entry{value: value, expiresAt: expiresAt}
	c.mutex.Unlock()
	return nil
}

func (c *Cache) Delete(ctx context.Context, key string) error {
	c.mutex.Lock()
	delete(c.items, key)
	c.mutex.Unlock()
	return nil
}

func (c *Cache) Has(ctx context.Context, key string) (bool, error) {
	c.mutex.RLock()
	defer c.mutex.RUnlock()
	e, found := c.items[key]
	return found && !e.expired(), nil
}

func (c *Cache) Increment(ctx context.Context, key string, delta int64) (int64, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	e, found := c.items[key]

	var current int64

	if found {
		if e.expired() {
			// Treat expired keys as missing.
			found = false
		} else {
			parsed, err := strconv.ParseInt(e.value, 10, 64)
			if err != nil {
				return 0, err
			}
			current = parsed
		}
	}

	current += delta

	var expiresAt time.Time
	if found {
		expiresAt = e.expiresAt
	}

	c.items[key] = entry{
		value:     strconv.FormatInt(current, 10),
		expiresAt: expiresAt,
	}

	return current, nil
}

func (c *Cache) Expire(ctx context.Context, key string, ttl time.Duration) error {
	if ttl < 0 {
		return cache.ErrInvalidTTL
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	e, found := c.items[key]
	if !found || e.expired() {
		return cache.ErrNotFound
	}
	var expiresAt time.Time
	if ttl > 0 {
		expiresAt = time.Now().Add(ttl)
	}
	e.expiresAt = expiresAt
	c.items[key] = e
	return nil
}
