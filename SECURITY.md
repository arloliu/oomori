# Security policy

## Supported versions

The newest release gets fixes.
An older release gets none: the fix is in a newer one.

## Reporting a vulnerability

Report it in private, through "Report a vulnerability" on the Security tab of the repository on GitHub.
Do not open a public issue for it.

Say which version of oomori, which kernel and which cgroup version,
and what makes it happen: a file's contents, a layout of mounts, or a sequence of calls.

## What is one

oomori reads files under `/proc` and the cgroup file system, and one environment variable.
It opens no connection and runs no command.
These are of interest:

- contents of a file, or a layout of mounts, that make a process crash, hang or read without bound;
- a limit that exists and is visible to the process, read as no limit;
- a read that follows a path outside the cgroup file system.

A process that the kernel killed for lack of memory under a guard is not one:
the guard is a hint, and the [user guide](docs/guide.md#what-the-guard-cannot-see) lists what it cannot see.
