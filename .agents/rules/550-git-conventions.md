# 550 - Git Conventions

Apply these rules when crafting commits, branches, or pull-request titles and descriptions.

## Branches
- Prefixes: `feat/`, `fix/`, `docs/`, `chore/`, `test/`, `refactor/`, `perf/`.
- Optional scope after the prefix: `feat/cgroup/v1-hierarchy`, `fix/sampler/stale-snapshot`.

## Flow
- One plan, one branch, one pull request.
  Branch from `main`, and name the branch by the plan's main change, not by its first commit.
  Stack a branch on another that is not merged only when the plan depends on it, and stack at most one deep.
- When a plan's status becomes done, stop and tell the owner the branch is ready,
  with a draft of the pull request's title and body.
  Do not start an unrelated plan on top of it before the owner has pushed it.
- A pull request merges only once CI passes: lint, vet, the unit tests with the race detector on amd64 and on arm64,
  the tests on macOS and on Windows, and the build for the other platforms.
  The kernel tests need a guest and run outside CI, on the target kernels.
- Merge by fast-forward: once CI passes, `git merge --ff-only` the branch into `main` locally and push `main`.
  No merge commit, no squash, and not the host's "Rebase and merge":
  research reports cite commit hashes, and a squash or the host's rebase rewrites them away from `main`.
- When `main` has moved, rebase the branch onto it before the pull request is opened.
  Measure after the last rebase, or cite the tag of the build that was measured, not a commit of the branch.
- A variant built only to be measured is not a branch to merge.
  Tag each one a tracked report cites as `exp/<date>-<name>`, with an annotated message saying what it changes,
  and cite the hash and the tag; delete the branch and its worktree once the measurement is done.
  The tags go to the remote with the pull request of the report that cites them.
- A worktree lives in `../oomori-wt/<name>`, beside the repository:
  not under `tmp/`, which must hold no `.go` files, and not in a scratch directory that a reboot clears.
  Remove it when the work in it is done.

## Commit Messages

### Format
- Follow [Conventional Commits](https://www.conventionalcommits.org/).
  A type prefix is required: `feat`, `fix`, `docs`, `chore`, `test`, `refactor`, `perf`, etc.
  An optional scope goes in parentheses, usually the package or the area: `fix(cgroup): ...`.
  Present tense.
- First line under 50 characters when possible; hard cap 100.

### Body — short and clear
The body explains WHY the change is needed and WHAT its PURPOSE is,
then summarises the MAIN CHANGES at a high level.
Keep it readable in under a minute.

Skip low-level details that belong in the code or the PR description:
- Per-function or per-file diffs (the code already shows them).
- Line-by-line walk-throughs.
- Review-iteration counts and rationale (e.g. how many rounds of reviewer feedback shaped the design).
- Exhaustive test enumerations.

Bias toward the reader who finds this commit via `git log` or `git blame` months later
and wants to understand the change quickly.

No sensitive data in commit messages either (`100-overview.md`, prime directive 2).

### No plan / review jargon
Future readers of `git log` and `git blame` have no access to in-progress plan documents or review reports.
Do NOT reference:
- Sequencing labels: `PR-1`, `PR-2`, `Phase 4`, ...
- Work-item and experiment IDs: `W12`, `E5`, `Q3`, ...
- Review-iteration jargon: `plan-review v2 P0-B`, `post-impl v3.1`, ...
- Anything under `tmp/`, or other material kept outside the repository.

Bad: `fix(cgroup): close E5+E6 per the research plan`.

Good: `fix(cgroup): count usage at every level above the leaf`.

Citing a tracked document's FILE PATH is fine —
the path stays discoverable; the section IDs inside it are not.

### Attribution
Never add `Co-Authored-By` or any other attribution trailers.

## Pull Requests
- The repository owner opens pull requests.
  Do not push a branch or open one unless asked.
- Title follows the same Conventional Commits format as the commit's first line.
- Body restates the WHY and PURPOSE for reviewers.
  Lead with domain language so a reviewer who hasn't read the plan can still understand the change.
