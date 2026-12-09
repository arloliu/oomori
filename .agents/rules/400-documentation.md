# 400 — Documentation

- All exported symbols have Godoc.
  The first line starts with the symbol name and is a one-sentence summary.
- Each public package has a `doc.go` with a package-level overview.
- Keep `README.md`, `docs/guide.md` and the site under `website/` in sync with the current exported API.
  `example_test.go` holds the calls the README shows, so that they are compiled with the tests.
- `CHANGELOG.md` follows Keep a Changelog and Semantic Versioning.
  A change a user of the library can see goes under `[Unreleased]` in the commit that makes it;
  a release moves that section under its version and date.

## Line breaking (semantic linefeeds)

**Break lines by meaning, not by column.**
A line ends where a thought ends.
This is the semantic linefeeds convention: default to one sentence per line, and break a long sentence only at a real clause boundary.

**Why it matters.**
Column-wrapped prose reflows the entire paragraph when one clause changes.
The diff then shows five changed lines where one sentence changed, and a reviewer cannot see what actually moved.
Semantic linefeeds keep the diff to the line that changed, and every line stays independently readable.

This file is written the way it prescribes.
Everything below follows from the principle.

### One sentence per line

Never put two independent sentences on the same line, not even a short one trailing the period of another.
Never break mid-clause to hit a column.

```go
// Package oomori provides a runtime memory guard for Go processes.
//
// A guard samples the memory limits and usage of the process in the background.
// Callers ask it whether an allocation is safe, and the answer comes from the latest sample.
// It lowers the chance of an out-of-memory kill and does not rule one out.
package oomori
```

Not this — adding one word to the first sentence reflows all five lines:

```go
// Package oomori provides a runtime memory guard for Go processes. A guard
// samples the memory limits and usage of the process in the background.
// Callers ask it whether an allocation is safe, and the answer comes from
// the latest sample. It lowers the chance of an out-of-memory kill and does
// not rule one out.
package oomori
```

### Long sentences

Past roughly 120 characters, start looking for a clause boundary.
The length is only the trigger to look; the boundary decides where the break lands.
If the sentence has no boundary near there, let the line run — an over-long line beats a sentence severed mid-clause.

A clause boundary is a semicolon, a colon, an em dash, a coordinating conjunction (`and`, `but`, `so`), or the start of a relative clause (`which`, `that`, `where`).
A comma between items of a list is not one.

```go
// A reservation counts against the available memory until it is released;
// a reservation that is never released lowers the available memory for the life of the process.
```

120 is a readability guide, not a gate.
**No linter checks line length in this repo** — `lll` is not enabled, and revive's `line-length-limit` is disabled in `.golangci.yaml`.
There is no tool to satisfy, so never wrap defensively.

### Never break these

Keep on one line whatever their length: URLs, compiler and lint directives (`//go:generate`, `//nolint:...`), generated file headers, and code inside indented Godoc examples.
Breaking a directive across lines silently stops it from applying.

### Markdown

Markdown gets the same treatment.
Renderers join consecutive lines back into one paragraph, so source line breaks cost the reader nothing and buy the same clean diffs.

```markdown
The sampler reads the memory limit and usage of every cgroup above the process.
The guard answers from the level that has the least room left.
```

Not this:

```markdown
The sampler reads the memory limit and usage of every cgroup above
the process. The guard answers from the level that has the least
room left.
```

Inside a list item the rule is unchanged — one sentence per line, continuation lines indented to the item's text.
Leave tables alone, since a row is one line by construction.

### Scope

Go comments, Godoc and internal alike, and markdown prose: `README.md`, `docs/`, and the rule files in `.agents/rules/`.
This repository has no column-wrapped legacy text; keep it that way.

## Template

```go
// FunctionName one-line summary.
//
// Longer description (optional).
//
// Parameters:
//   - param1: constraints
//   - param2: expected values
//
// Returns:
//   - Type: meaning
//   - error: failure conditions
//
// Example:
//
//	result, err := FunctionName(input)
func FunctionName(param1 T1, param2 T2) (Result, error) { }
```

Omit `Parameters` / `Returns` sections when there are none.
Simple getters need only a one-liner.
