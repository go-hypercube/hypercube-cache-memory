package memorycache

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-hypercube/go-hypercube/cache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCache_Shutdown verifies that New's janitor exits and shutdown is repeatable.
func TestCache_Shutdown(t *testing.T) {
	c := New()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	require.NoError(t, c.Shutdown(ctx))
	select {
	case <-c.done:
	default:
		t.Fatal("Shutdown returned before the janitor exited")
	}
	require.NoError(t, c.Shutdown(ctx))
}

// TestCache_ShutdownConcurrent verifies that callers share one stop request and completion.
func TestCache_ShutdownConcurrent(t *testing.T) {
	c := New()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	const callers = 32
	start := make(chan struct{})
	results := make(chan error, callers)
	for range callers {
		go func() {
			<-start
			results <- c.Shutdown(ctx)
		}()
	}
	close(start)
	for range callers {
		require.NoError(t, <-results)
	}
	require.NoError(t, c.Shutdown(ctx))
}

// TestCache_ShutdownCancellation verifies cancellation requests termination even
// before the janitor starts, and later callers can still wait for completion.
func TestCache_ShutdownCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Control janitor startup so shutdown must observe an incomplete exit.
		c := &Cache{stop: make(chan struct{}), done: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.ErrorIs(t, c.Shutdown(ctx), context.Canceled)
		select {
		case <-c.stop:
		default:
			t.Fatal("canceled shutdown did not request termination")
		}
		select {
		case <-c.done:
			t.Fatal("completion signaled before janitor startup")
		default:
		}

		// Fake time advances while Shutdown waits, exercising deadline expiry.
		deadlineCtx, deadlineCancel := context.WithTimeout(t.Context(), time.Second)
		defer deadlineCancel()
		require.ErrorIs(t, c.Shutdown(deadlineCtx), context.DeadlineExceeded)

		go c.runJanitor(time.Minute)
		retryCtx, retryCancel := context.WithTimeout(t.Context(), time.Second)
		defer retryCancel()
		require.NoError(t, c.Shutdown(retryCtx))
		<-c.done
	})
}

// TestCache_ShutdownPreservesEntries verifies storage and lazy expiry remain usable.
func TestCache_ShutdownPreservesEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		require.NoError(t, c.Set(ctx, "permanent", "value", 0))
		require.NoError(t, c.Set(ctx, "temporary", "10", time.Second))
		require.NoError(t, c.Shutdown(ctx))

		value, err := c.Get(ctx, "temporary")
		require.NoError(t, err)
		assert.Equal(t, "10", value)

		// Advance fake time past expiration and the former sweep interval.
		time.Sleep(2 * time.Minute)
		assert.Len(t, c.items, 2)
		value, err = c.Get(ctx, "permanent")
		require.NoError(t, err)
		assert.Equal(t, "value", value)
		_, err = c.Get(ctx, "temporary")
		require.ErrorIs(t, err, cache.ErrNotFound)
		exists, err := c.Has(ctx, "temporary")
		require.NoError(t, err)
		assert.False(t, exists)
		require.ErrorIs(t, c.Expire(ctx, "temporary", time.Second), cache.ErrNotFound)
		count, err := c.Increment(ctx, "temporary", 1)
		require.NoError(t, err)
		assert.Equal(t, int64(1), count)
		require.NoError(t, c.Set(ctx, "new", "value", 0))
		require.NoError(t, c.Delete(ctx, "permanent"))
		exists, err = c.Has(ctx, "permanent")
		require.NoError(t, err)
		assert.False(t, exists)
	})
}
