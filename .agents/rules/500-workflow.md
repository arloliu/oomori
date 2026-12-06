# 500 — Workflow

## Setup

`mise install` — Go and golangci-lint at the versions `mise.toml` pins.
Run it once per clone and after `mise.toml` changes.

## Before commit

1. `make lint` — fix all issues.
2. `make test` — must pass with the race detector.
3. Touched a parser of a kernel file?
   Run its fuzz target.
4. Touched the query fast path?
   Run its benchmarks before and after, and check the change against `600-perf-sec.md`.
5. Changed exported API or documented behavior?
   Update `README.md`, `docs/guide.md`, `doc.go` and `example_test.go`,
   and add a line under `[Unreleased]` of `CHANGELOG.md`.
6. Search the diff for sensitive data (`100-overview.md`, prime directive 2) before staging.
7. Working from a plan?
   Tick the steps this commit completes and keep its status line current (`450-docs-and-plans.md`).

## Commits

See `550-git-conventions.md` for branch, commit-message, and pull-request conventions.

## Local working area

- Drafts, raw output and scratch go under the gitignored `tmp/<topic>/`.
  Plans and research that others should read are tracked under `docs/` (`450-docs-and-plans.md`).
- Never put `.go` files under `tmp/`: `./...` picks them up, so they break the build, the tests and the linter.

## Review checklist

- [ ] Correctness
- [ ] No sensitive data: names, hosts, local paths
- [ ] The fast path still does no file read, no system call and no garbage collection
- [ ] The room left is still computed over the whole cgroup hierarchy, on cgroup v1 and v2
- [ ] Tests fail when the behaviour they guard changes, and pass on any host
- [ ] Docs updated for exported API changes
- [ ] New comments and prose use semantic linefeeds (`400-documentation.md`)

## Make targets

```bash
make lint    # golangci-lint run
make fmt     # golangci-lint fmt (goimports)
make vet     # go vet
make check   # lint + vet
make test    # all packages, -short, -race
make bench   # every benchmark
make ci      # check + test
make plans   # every plan with its status
make update-pkg-cache  # after a release: the proxy fetches the newest v* tag
```

Run `make` with no target for the help list.
