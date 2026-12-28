# hypercube-cache-memory

In-process, in-memory driver for [go-hypercube](https://github.com/go-hypercube/go-hypercube)'s `cache.Cache` interface. No external dependencies — useful for tests, local development, or single-instance deployments.

## Install

```bash
go get go get github.com/go-hypercube/hypercube-cache-memory
```

## Usage

```go
import memorycache "github.com/go-hypercube/hypercube-cache-memory"

cache := memorycache.New()

app := hypercube.New(cfg, db, cache)
```

The owner of each cache must call `Shutdown` when its background janitor is no
longer needed. For example, bound the wait when the application exits:

```go
import (
    "context"
    "log"
    "time"

    memorycache "github.com/go-hypercube/hypercube-cache-memory"
)

c := memorycache.New()
defer func() {
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    if err := c.Shutdown(ctx); err != nil {
        log.Printf("memory cache shutdown: %v", err)
    }
}()
```

`Shutdown` is safe to call concurrently or repeatedly. It requests termination
even if the caller's context is already canceled. If the wait returns a context
error, another call can still wait for completion with a fresh context.
Shutdown stops the janitor without clearing entries or disabling cache operations;
reads still check expiration, but expired entries are no longer swept. This method
is provided by the concrete `*memorycache.Cache` type.

## Notes

- `New()` returns `*memorycache.Cache`, which implements `cache.Cache`.
- Implements the full `github.com/go-hypercube/go-hypercube/cachee` interface: `Get`, `Set`, `Delete`, `Has`, `Increment`, `Expire`.
- Misses map to `cache.ErrNotFound`; negative TTLs return `cache.ErrInvalidTTL`.
- Data lives only in the process's memory — nothing is shared across instances or survives a restart. Not suitable for multi-instance deployments; use `hypercube-cache-redis` or `hypercube-cache-memcached` for that.
- A background goroutine sweeps expired keys once a minute; reads also check expiry lazily, so an expired-but-unswept key is never returned as a hit.

## License

MIT

## Testing with CI services

Run ordinary tests without service variables:

```sh
go test -race -count=1 -timeout=5m -v ./...
make lint
```

This package needs no backend services.

Local CI compatibility: run `make ci-check` before pushing changes. See
[local CI checks](docs/local-ci.md) for prerequisites, full tests, and logs.
