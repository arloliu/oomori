# 450 — Specification, design, plans and research

`docs/` holds five kinds of document.
Each has its own lifecycle; do not mix two kinds in one file.

| Document | Answers | Changes when | Goes stale |
|---|---|---|---|
| `docs/spec.md` | what oomori must do | the repository owner decides something | no — it is the current truth |
| `docs/design.md` | how it is done now, and why | an experiment or the implementation settles something | no — it is the current truth |
| `docs/guide.md` | how a program uses oomori | the API, a default or a piece of advice changes | no — it is the current truth |
| `docs/plans/NNN-<slug>.md` | what is being done next, and how far it is | work is in progress | yes — frozen when done |
| `docs/research/YYYY-MM-DD-<slug>.md` | what was measured or read | never, once written | yes — superseded by a newer file |

All of them are in English, follow the line-breaking rule of `400-documentation.md`,
and contain no sensitive data (`100-overview.md`, prime directive 2).
The program oomori was first written for is called "the first consumer" and is never named.

## Specification and design

- `docs/spec.md` is the only statement of the requirements.
  Do not change a requirement without a decision from the owner; record the decision in its decision log.
- `docs/design.md` describes the design as it stands, not its history.
  Label a claim about the kernel or another library as measured, read or unverified, and cite the research file for it.
- An open question stays open until a plan settles it.
  A recommendation is not a decision.

## User guide

- `docs/guide.md` is for the reader who calls oomori: what to call, what to set and what to expect.
  `README.md` introduces the library and shows each use once; the guide has the rest.
- It states no requirement and gives no reason at length:
  its numbers are those of `docs/design.md` or of a research file, which it links for the evidence.
- A statement the specification's decision log says the documentation makes is in the guide or in the README.

## User site

- `website/` is the source of the site that `mkdocs.yml` builds and `.github/workflows/docs.yml` publishes from `main`.
  It is outside `docs/`, so the specification, the design, the plans and the research are not published as pages.
- It is short and task-led: getting started, and best practices for one process, several processes and a small CPU limit.
  The guide stays the full reference; the site links to it and does not copy it whole.
- Its numbers are those of the guide or of a research file, copied exactly, and it says where nothing was measured.
- Links out of `website/` are absolute GitHub URLs:
  `make site` builds in strict mode, and a relative link out of it fails.

## Plans

One plan is one deliverable that can be finished on its own, roughly one to a few pull requests.

The status is a line in the file, and a plan never moves:

```markdown
# 003 — Sampler, reservations and the guard's query path

- Status: wip
```

| Status | Meaning |
|---|---|
| `todo` | agreed, not started |
| `wip` | in progress |
| `done` | finished; the file is frozen |
| `dropped` | will not be done; the file stays and says why |

Other documents and commit messages cite a plan by its path, so a path that changed with the status would break them.
`make plans` lists every plan with its status; there is no separate index to keep in step.

Sections, in this order: Goal, Scope, Steps, Verification, Outcome.
An experiment is a step: say what it measures, and put its pass condition under Verification.

- `todo`: rewrite freely.
- `wip`: tick a step in the same commit as the work that completes it.
  When the plan changes, edit it; git keeps the old version.
- `done`: fill in Outcome — what was built, how it differs from the plan, which research files it produced —
  then leave the file alone.

Before a plan is marked `done`, move everything that describes current behaviour into
`docs/spec.md`, `docs/design.md`, `docs/guide.md`, `README.md` or Godoc.
A finished plan is history.
Nobody should have to read one to learn how oomori works.

## Research

- One file per study or experiment: the environment (kernel, cgroup version, Go version), the method,
  the raw result, the conclusion and the limits of what was checked.
- A research file is not edited after it is written.
  When a later finding contradicts it, write a new file that names the one it supersedes,
  and add a single line to the old file pointing at the new one.

## What stays in `tmp/`

Drafts, raw output, kernel images and any note that contains sensitive data, such as notes on the first consumer.
Nothing in a tracked file may cite a path under `tmp/`.
