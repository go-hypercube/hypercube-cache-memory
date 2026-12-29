package memorycache

import (
	"context"
	"time"

	"github.com/go-hypercube/go-hypercube/cache"
)

// lockEntry records one acquisition's identity and backend deadline.
type lockEntry struct {
	// owner is unique for each acquisition, including reacquisition in one process.
	owner *memoryLock
	// expiresAt is exclusive: ownership is lost at this instant.
	expiresAt time.Time
}

// memoryLock serializes all transitions under its cache's mutex.
type memoryLock struct {
	// store owns the lock map and clock.
	store *Cache
	// key names the resource.
	key string
	// released records confirmed successful release, protected by store.mutex.
	released bool
}

// Lock immediately acquires an expiring lock within this cache instance.
func (c *Cache) Lock(ctx context.Context, key string, ttl time.Duration) (cache.Lock, error) {
	if key == "" {
		return nil, cache.ErrInvalidLockKey
	}
	if ttl < time.Millisecond {
		return nil, cache.ErrInvalidLockTTL
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := c.now()
	if e, ok := c.locks[key]; ok && now.Before(e.expiresAt) {
		return nil, cache.ErrLockHeld
	}
	l := &memoryLock{store: c, key: key}
	c.locks[key] = lockEntry{owner: l, expiresAt: now.Add(ttl)}
	return l, nil
}

// Renew resets this acquisition's live deadline without reviving ownership.
func (l *memoryLock) Renew(ctx context.Context, ttl time.Duration) error {
	if ttl < time.Millisecond {
		return cache.ErrInvalidLockTTL
	}
	c := l.store
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	e := c.locks[l.key]
	now := c.now()
	if l.released || e.owner != l || !now.Before(e.expiresAt) {
		return cache.ErrLockLost
	}
	e.expiresAt = now.Add(ttl)
	c.locks[l.key] = e
	return nil
}

// Release removes only this acquisition's live ownership and confirms cleanup.
func (l *memoryLock) Release(ctx context.Context) error {
	c := l.store
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if l.released {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e := c.locks[l.key]
	if e.owner != l || !c.now().Before(e.expiresAt) {
		return cache.ErrLockLost
	}
	delete(c.locks, l.key)
	l.released = true
	return nil
}
