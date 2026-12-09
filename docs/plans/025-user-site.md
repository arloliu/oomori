# 025 — A site for the users of the library

- Status: done

## Goal

Give a program that uses oomori a short site to start from,
with best practices for the three ways it is run: one process, several processes in one container,
and a container with a small CPU limit.

## Scope

- Material for MkDocs, built from `website/` and published to GitHub Pages from `main`.
- Five pages: home, getting started, and one page for each of the three cases.
- No new measurement: the site repeats the numbers of the guide and of the research files.

Out of scope: a copy of the guide, and a run under a CPU quota smaller than 300 millicores.

## Steps

- [x] `mkdocs.yml`, `requirements-docs.txt`, `website/` and the logo moved into it.
- [x] The workflow that builds every pull request in strict mode and deploys from `main`.
- [x] The pages.
- [x] `make site`, and the rules that say where the site lives and what it keeps in step with.

## Verification

- `make site` builds with no warning in strict mode.
- Every number on a page is in `docs/guide.md` or in the research file the page links.
- The small CPU page says that nothing was measured under 300 millicores.

## Outcome

Built as planned.
Published at https://oomori.allurio.dev/, through GitHub Pages with "GitHub Actions" as its source.
Nothing was measured under a quota smaller than 300 millicores;
the small CPU page says so and gives the figures measured at 300 millicores and one processor.
