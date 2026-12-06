# oomori — Agent Configuration

Guidance for any agent tool working in this repository.
Tool-specific entry points (`CLAUDE.md`) import this file.

## What this project is

**oomori** (`github.com/arloliu/oomori`) is a Go library that provides a runtime memory guard:
a process asks it, at run time, whether an allocation is safe to make.
Its goal is a cheap, early hint that memory is running short,
so that the process sheds on its own and recovers fast after;
it lowers the chance of an out-of-memory kill and does not guarantee that one never happens.
Consumed as a dependency; no binary.

`docs/spec.md` holds the requirements and the starting parameters;
`docs/design.md` holds the current design;
`docs/guide.md` tells a program that uses oomori what to call and what to expect.

## Working principles

- Surface uncertainty before coding; minimum change that solves the problem; verify, do not guess.
- No sensitive data in the repository:
  no company, site, host or person names, no local paths.
- Plans live in `docs/plans/` and their status is a line in the file (`make plans`).
  Look there for work in progress before starting a design from nothing.
- `tmp/` is the gitignored local working area for drafts, raw output and notes that contain sensitive data.
  Never put `.go` files under it, because `./...` picks them up.

## Git

Never add `Co-Authored-By` or any attribution trailer.
Branches, commit messages and pull requests follow `550-git-conventions.md`.
The repository owner opens pull requests; do not push unless asked.

## Rules

Rules are in `.agents/rules/`.
Read any file whose topic matches the task before editing code or documents.

| File | Topic |
|------|-------|
| `050-principles.md` | Working principles |
| `100-overview.md` | Purpose, where the requirements are, toolchain, prime directives |
| `200-coding-style.md` | Go idioms, error handling, file layout |
| `300-testing.md` | Test organization, fixtures, real-kernel tests, async rules |
| `400-documentation.md` | Godoc format, comment and prose line breaking (semantic linefeeds) |
| `450-docs-and-plans.md` | Specification, design, plans and research: what goes where, plan status |
| `500-workflow.md` | Setup, pre-commit checks, the steps of a release, make targets |
| `550-git-conventions.md` | Branch, commit-message and pull-request conventions |
| `600-perf-sec.md` | The query fast path and the parsing of kernel files |
| `700-lint-after-write.md` | Lint workflow |
