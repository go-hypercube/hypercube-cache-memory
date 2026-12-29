package memorycache

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/go-hypercube/go-hypercube/cache"
	"github.com/go-hypercube/go-hypercube/cache/cachetest"
	"github.com/stretchr/testify/require"
)

// TestCacheLocks applies the portable ownership suite to one memory instance.
func TestCacheLocks(t *testing.T) {
	cachetest.RunLocks(t, func(t *testing.T) cachetest.LockFixture {
		t.Helper()
		c := newWithClock(time.Now)
		t.Cleanup(func() { require.NoError(t, c.Shutdown(context.Background())) })
		return cachetest.LockFixture{First: c, Second: c, Expire: func(key string) {
			c.mutex.Lock()
			e := c.locks[key]
			e.expiresAt = time.Time{}
			c.locks[key] = e
			c.mutex.Unlock()
		}, CheckValueIsolation: func(key string) {
			require.NoError(t, c.Set(t.Context(), key, "value", time.Hour))
			require.NoError(t, c.Expire(t.Context(), key, time.Millisecond))
			require.NoError(t, c.Delete(t.Context(), key))
		}}
	})
}

// TestLockRenewResetsTTL checks exact deadlines using a clock fixed before startup.
func TestLockRenewResetsTTL(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	c := newWithClock(func() time.Time { mu.Lock(); defer mu.Unlock(); return now })
	defer func() { require.NoError(t, c.Shutdown(context.Background())) }()
	l, err := c.Lock(t.Context(), "key", time.Second)
	require.NoError(t, err)
	mu.Lock()
	now = now.Add(500 * time.Millisecond)
	mu.Unlock()
	require.NoError(t, l.Renew(t.Context(), time.Second))
	mu.Lock()
	now = now.Add(500 * time.Millisecond)
	mu.Unlock()
	require.NoError(t, l.Renew(t.Context(), time.Second))
	mu.Lock()
	now = now.Add(time.Second)
	mu.Unlock()
	require.ErrorIs(t, l.Renew(t.Context(), time.Second), cache.ErrLockLost)
	require.ErrorIs(t, l.Release(t.Context()), cache.ErrLockLost)
}

// TestLockAfterShutdown verifies lazy expiry without starting another janitor.
func TestLockAfterShutdown(t *testing.T) {
	c := New()
	require.NoError(t, c.Shutdown(t.Context()))
	l, err := c.Lock(t.Context(), "key", time.Minute)
	require.NoError(t, err)
	c.mutex.Lock()
	e := c.locks["key"]
	e.expiresAt = time.Time{}
	c.locks["key"] = e
	c.mutex.Unlock()
	require.ErrorIs(t, l.Release(t.Context()), cache.ErrLockLost)
	_, err = c.Lock(t.Context(), "key", time.Minute)
	require.NoError(t, err)
	other := New()
	defer func() { require.NoError(t, other.Shutdown(context.Background())) }()
	_, err = other.Lock(t.Context(), "key", time.Minute)
	require.NoError(t, err)
}

// TestLockConcurrentReleaseRenew proves a confirmed release cannot be revived.
func TestLockConcurrentReleaseRenew(t *testing.T) {
	c := New()
	defer func() { require.NoError(t, c.Shutdown(context.Background())) }()
	l, err := c.Lock(t.Context(), "key", time.Minute)
	require.NoError(t, err)
	var wg sync.WaitGroup
	wg.Go(func() { require.NoError(t, l.Release(t.Context())) })
	wg.Go(func() {
		err := l.Renew(t.Context(), time.Minute)
		if err != nil {
			require.ErrorIs(t, err, cache.ErrLockLost)
		}
	})
	wg.Wait()
	require.ErrorIs(t, l.Renew(t.Context(), time.Minute), cache.ErrLockLost)
	_, err = c.Lock(t.Context(), "key", time.Minute)
	require.NoError(t, err)
}
