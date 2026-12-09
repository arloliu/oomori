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
   Update `README.md`, `docs/guide.md`, the pages under `website/`, `doc.go` and `example_test.go`,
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

## Release

A release is an annotated tag `vX.Y.Z` on a commit of `main`; an `exp/` tag is not one.
The owner releases, or asks for it.
In this order:

1. **What changed since the last release tag, and what it owes.**
   A change that owes a run has a report under `docs/research/` that names the commit it measured.
   A run of an earlier commit counts when nothing it measures changed after it.

   | Changed since the last release | Owed before the tag |
   |---|---|
   | documents, tests, the workflow | nothing more |
   | a parser of a kernel file | its fuzz target |
   | the query path | its benchmarks before and after, with no allocation (`600-perf-sec.md`) |
   | how the cgroup levels are resolved or read | the `resolve` and `guard` parts of `kerneltest/guest/vm.sh`, on both target kernels |
   | what a sample costs: what it reads, parses or allocates, with no rule changed | the cost runs |
   | a rule of the guard: what it admits, when it samples, when it returns memory | 20 kill runs on each target kernel, and the cost runs (`docs/spec.md`, acceptance 1 and 4) |

   The cost runs are the fixed set the decision of 2026-12-04 in `docs/spec.md` asks for after a change:
   the cells of the report that last confirmed the cost, today `docs/research/2026-12-07-runs-owed-before-v1.md`,
   read against the control that waits as a refused caller does.
   What the owner accepted in the decision log of `docs/spec.md` is not run again to clear it.
2. **The version**, by the compatibility section of `docs/guide.md`:
   a break is a major version, and a minor one before v1.0.0;
   an addition, a changed default or a changed rule of the guard is a minor version; anything else is a patch.
3. **The changelog.**
   Move `[Unreleased]` under the version and its date, and bring the links at the end of the file in step,
   in a commit that reaches `main` as any change does.
4. **The commit.**
   The commit of step 3, once it is on `main`, is the one released.
   Every job of the workflow passed on it: read the run by its commit, not by its branch.
5. **The tag.**
   Tag that commit, push the tag, and read it back from the remote:
   `git ls-remote origin 'refs/tags/vX.Y.Z^{}'` gives the commit of step 4.
   A pushed tag is never moved or deleted; a mistake is corrected by a new version.
6. **The proxy.**
   `make update-pkg-cache` asks for the newest `v*` tag of the local clone: check that it names the tag of step 5.

v1.0.0 waits for three things more, each by the owner's word:

- the owner has read the compatibility section of `docs/guide.md`, and the decision log of `docs/spec.md` has it;
- the first consumer has run a release under its own load, not only built against it;
- private reporting of vulnerabilities is enabled on the repository, as `SECURITY.md` tells a reporter to use it.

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
make site    # the user site, strict (pip install -r requirements-docs.txt first)
make update-pkg-cache  # after a release: the proxy fetches the newest v* tag
```

Run `make` with no target for the help list.
