# Get started

## Install

```sh
go get github.com/arloliu/oomori
```

oomori needs Go 1.25 or later.

## Create one guard

Create one guard in `main`, pass it to the code that asks, and close it at the end.
A background goroutine samples the memory every 100 ms, and every query answers from the last sample.

```go
g, err := oomori.New()
if errors.Is(err, oomori.ErrInvalidConfig) {
    return err // a mistake to fix, such as a mistyped OOMORI_MEMORY_LIMIT
}
if err != nil {
    log.Printf("memory guard is off: %v", err)
    g = oomori.Unlimited() // admits every request and reads nothing
}
defer g.Close()
```

`New` fails where it cannot read the memory safely, such as cgroup v1 with `memory.use_hierarchy` of 0.
A program that must start anyway falls back to `Unlimited`, but still stops on `ErrInvalidConfig`.

## Pick a call

| Call | Takes the room | Waits | Use it for |
|---|---|---|---|
| `CanAllocate(n)` | no | never | a hint on the hot path |
| `Available()` | no | never | a number to compare or to log |
| `TryReserve(n)` | yes | never | a large allocation, or callers that ask at the same time |
| `Reserve(ctx, n)` | yes | until `ctx` is done | work that may wait for room |
| `Level()` | no | never | shedding before a refusal |

### Ask on the hot path

```go
func (s *Server) Handle(msg []byte) error {
    if !s.guard.CanAllocate(int64(len(msg))) {
        return ErrBusy
    }
    s.queue.Push(msg)
    return nil
}
```

`CanAllocate` holds nothing: callers that ask at the same instant all pass against the same number.
Use it where each request is small beside the safety margin.

### Reserve a large allocation

```go
r, err := g.TryReserve(size)
if err != nil {
    return err // ErrInsufficientMemory, ErrStale, ErrClosed or ErrInvalidSize
}

buf := make([]byte, size)
fill(buf)

r.Release() // once the memory has been written, not before
```

The kernel charges a page when it is first written.
A reservation released before that leaves the memory in no account.

### Shed by the level, then reclaim

```go
level := g.Level()
if level == oomori.LevelNormal {
    return nil
}

part := 0.1
if level == oomori.LevelCritical {
    part = 0.5 // critical can come with no low before it
}
cache.DropOldest(part)

r, err := g.Reclaim(ctx)
if err != nil {
    return err
}
log.Printf("available after shedding: %d bytes", r.Available)
```

What a program drops still counts as used until the Go runtime collects it.
`Reclaim` asks for that collection and waits for a sample taken after it.
The guard pushes nothing: a program that makes no query reads the level in a loop of its own.

## Watch it

```go
st := g.Stats()
log.Printf("state=%s level=%s available=%d of %d, tightest=%s, rejections=%d",
    st.State, st.Level, st.Available, st.Total, st.Tightest, st.Rejections)
```

Worth a metric or an alert:
`State` other than healthy, `Level` away from normal, `Rejections` as a rate,
and `CgroupVisible` false in a container.

## Next

Pick the page that matches how your program runs:
[one process](best-practices/single-process.md),
[several processes in one container](best-practices/several-processes.md),
or [a small CPU limit](best-practices/small-cpu.md).
