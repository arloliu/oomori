# oomori 大盛り

![oomori logo: a Go gopher eating an extra-large bowl of rice](assets/images/oomori-logo.png)

**大盛り** (*ōmori*) is how you order the large serving in Japan.
A Go process orders its memory that way too, and the kernel's way to say "the bowl is full" is the OOM killer.

oomori tells a Go process that its memory is nearly full, cheaply and early,
so that it drops a cache or a queue on its own and carries on.

```go
g, err := oomori.New()
if err != nil {
    return err
}
defer g.Close()

if !g.CanAllocate(int64(len(msg))) {
    return ErrBusy // memory is short: refuse, drop or shed
}
```

!!! warning "A hint, not a defence"
    oomori lowers the chance of an out-of-memory kill.
    It does not rule one out.

## What it does

- **Queries that cost almost nothing.**
  `CanAllocate`, `Available`, `Level` and `TryReserve` load atomic values and nothing else,
  so you can ask once for every message.
- **An early warning.**
  `Level` reads normal, low or critical, so a program sheds before a request is refused.
- **Room back after shedding.**
  `Reclaim` collects, returns the memory to the system and reports the room that came back.
- **The whole cgroup hierarchy, v1 and v2.**
  The level with the least room decides, and page cache that can be dropped does not count as used.
- **No dependencies.**
  The standard library alone, no cgo, Go 1.25 or later.

## Where to go next

| You want to | Read |
|---|---|
| add oomori to a program | [Get started](getting-started.md) |
| guard one process, on a host or in a container | [One process](best-practices/single-process.md) |
| run a server and its plugins in one container | [Several processes in one container](best-practices/several-processes.md) |
| run under a CPU limit of a fraction of a processor | [A small CPU limit](best-practices/small-cpu.md) |
| look up every call, option and number | the [user guide](https://github.com/arloliu/oomori/blob/main/docs/guide.md) |
