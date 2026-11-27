#!/usr/bin/env bash
# Runs inside the guest, next to the samplecost probe, and uses sudo where root is needed.
# Docker must already be there for mountid and cost; vm.sh containers installs it.
#
# Usage: samplecost.sh mountid|cost|descriptors
#
# mountid      Is every directory and file of the levels on the mount that mountinfo names?
#              On the node, and in a container that is not privileged.
# cost         What does one sample cost?
#              On the node, in such a container, and on the node with 1000 more mounts.
# descriptors  What does a descriptor kept open read after its file changed, after a mount was placed over it,
#              and after the cgroup was replaced under the same path?
#              On the node, and the whole of it as root.
set -euo pipefail

image=docker.io/library/busybox:1.36
dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/samplecost
# What the freshness check writes is a quarter of the container's limit, so the check is never what gets killed.
container_limit=256m
write=64
samples=5000
extra_mounts=1000

# Docker would make a directory in place of a binary that is not there.
if [ ! -x "$probe" ]; then
	echo "no samplecost binary beside this script; vm.sh builds and pushes it" >&2
	exit 1
fi

sec() {
	echo
	echo "## $*"
}

environment() {
	sec environment
	uname -r
	stat -fc 'cgroup file system: %T' /sys/fs/cgroup
	# The two files the probe resolves from, as a process on the node reads them: no earlier run recorded them.
	sec "/proc/self/cgroup on the node"
	cat /proc/self/cgroup
	sec "/proc/self/mountinfo on the node (cgroup lines)"
	grep cgroup /proc/self/mountinfo || true
}

need_docker() {
	if ! command -v docker >/dev/null; then
		echo "docker is not installed in the guest; run vm.sh containers first" >&2
		exit 1
	fi
	sudo docker info --format 'docker {{.ServerVersion}}, cgroup driver {{.CgroupDriver}}'
}

# A container with a memory limit and no privileges, which has nothing of the probe but its binary.
in_container() {
	sudo docker run --rm -v "$probe:/samplecost:ro" --memory "$container_limit" "$image" /samplecost "$@"
}

# modes COMMAND...: the four timed ways of reading, then the freshness check.
modes() {
	local mode
	for mode in reopen reopen-check kept resolve; do
		# Every run describes the levels it found, and the freshness check below prints that once;
		# the last line is the measurement.
		"$@" -mode "$mode" -n "$samples" | tail -n 1
	done
	"$@" -mode fresh -write "$write"
}

mountid() {
	local failed=0
	need_docker
	environment
	sec "mount IDs on the node"
	"$probe" -mode mountid || failed=1
	sec "mount IDs in a container, limit $container_limit, not privileged"
	in_container -mode mountid || failed=1
	return "$failed"
}

cost() {
	need_docker
	environment
	sec "cost on the node"
	modes "$probe"
	sec "cost in a container, limit $container_limit, not privileged"
	modes in_container
	sec "cost on the node with $extra_mounts more mounts"
	scratch=$(mktemp -d)
	trap 'rmdir "$scratch"' EXIT
	sudo unshare -m --propagation private bash "$dir/${0##*/}" padded "$scratch"
}

# padded DIRECTORY: the cost run with more lines in mountinfo.
# It runs as root in a mount namespace of its own:
# the mounts end with the namespace however the run ends, and systemd on the node never sees them.
padded() {
	local i
	mount -t tmpfs pad "$1"
	for i in $(seq "$extra_mounts"); do
		mkdir "$1/$i"
		mount -t tmpfs pad "$1/$i"
	done
	modes "$probe"
}

# phase LINE: sends one line to the probe and prints what it answers, up to the line that ends the answer.
# Nothing is mounted or changed while the probe is still reading, because this returns only then.
# The answer stays in $answer for expect and refuse.
phase() {
	local line
	answer=
	echo "$1" >&3
	while IFS= read -r line <&4; do
		[ "$line" = "done $1" ] && return 0
		echo "$line"
		answer+=$line$'\n'
	done
	echo "the probe ended before it answered: $1" >&2
	exit 1
}

# expect WHAT PATTERN: some line of the last answer has to match.
expect() {
	if grep -Eq -- "$2" <<<"$answer"; then
		echo "OK $1"
	else
		echo "FAIL $1"
		failed=1
	fi
}

# refuse WHAT PATTERN: no line of the last answer may match.
refuse() {
	if grep -Eq -- "$2" <<<"$answer"; then
		echo "FAIL $1"
		failed=1
	else
		echo "OK $1"
	fi
}

cleanup() {
	umount "$cg/$limit" 2>/dev/null || true
	umount "$cg" 2>/dev/null || true
	rmdir "$cg.old" 2>/dev/null || true
	# The probe ends when its input closes; the signal is for a probe that never came as far as opening it.
	exec 3>&- 4<&-
	if [ -n "${pid:-}" ]; then
		kill "$pid" 2>/dev/null || true
		wait "$pid" 2>/dev/null || true
	fi
	rmdir "$cg" 2>/dev/null || {
		sleep 1
		rmdir "$cg" || echo "left behind: $cg" >&2
	}
	rm -rf "$scratch"
}

descriptors() {
	if [ "$(id -u)" != 0 ]; then
		echo "descriptors has to run as root: it makes a cgroup and mounts over it" >&2
		exit 1
	fi
	if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
		base=/sys/fs/cgroup
		limit=memory.max
	else
		base=/sys/fs/cgroup/memory
		limit=memory.limit_in_bytes
	fi
	# A real limit is a whole number of pages, so this value cannot be one.
	local fake=424242 before=536870912 after=402653184 replaced=335544320 f
	cg=$base/oomori-descriptors
	scratch=$(mktemp -d)
	failed=0
	trap cleanup EXIT
	# A write to a probe that has ended must fail, not kill this script before it cleans up.
	trap '' PIPE

	sec environment
	uname -r
	stat -fc 'cgroup file system: %T' /sys/fs/cgroup

	mkdir "$cg"
	if [ ! -e "$cg/$limit" ]; then
		echo "$cg has no $limit: the memory controller is not enabled below $base" >&2
		exit 1
	fi
	echo "$before" >"$cg/$limit"
	mkdir "$scratch/fake"
	for f in "$cg"/*; do
		echo "$fake" >"$scratch/fake/${f##*/}"
	done

	# The shell moves itself into the cgroup and then becomes the probe,
	# so the probe resolves the cgroup as its own and what it writes to is charged there.
	mkfifo "$scratch/in" "$scratch/out"
	sh -c 'echo $$ >"$1/cgroup.procs" && shift && exec "$@"' sh "$cg" "$probe" -mode hold -write "$write" \
		<"$scratch/in" >"$scratch/out" &
	pid=$!
	exec 3>"$scratch/in" 4<"$scratch/out"

	sec "descriptors taken, limit $before"
	phase start
	refuse "before any change every read is of the real file on the cgroup mount" 'mount=OTHER|error='

	sec "1. freshness: the limit changed to $after"
	echo "$after" >"$cg/$limit"
	phase limit-changed
	expect "the kept descriptor reads the new limit" "^READ limit-changed $limit kept-fd .* value=$after\$"
	expect "a descriptor opened by path reads the new limit" "^READ limit-changed $limit open-by-path .* value=$after\$"

	sec "1. freshness: the usage and memory.stat after the probe wrote to $write MiB of new memory"
	phase alloc
	expect "the kept descriptor of the usage file followed" '^FRESH memory\.(current|usage_in_bytes):'
	expect "the kept descriptor of memory.stat followed" '^FRESH memory\.stat '

	sec "2. a file holding $fake bound over $limit"
	mount --bind "$scratch/fake/$limit" "$cg/$limit"
	phase file-covered
	expect "the mount is in place: an open by path reads the covering file" \
		"^READ file-covered $limit open-by-path .* mount=OTHER value=$fake\$"
	umount "$cg/$limit"
	phase file-uncovered
	refuse "after the unmount every read is of the real file again" "mount=OTHER|value=$fake\$|error="

	sec "3. a directory of files holding $fake bound over the directory of the level"
	mount --bind "$scratch/fake" "$cg"
	phase directory-covered
	expect "the mount is in place: an open of the directory by path is on another mount" \
		'^READ directory-covered \. open-by-path .* mount=OTHER'
	umount "$cg"
	phase directory-uncovered
	refuse "after the unmount every read is of the real file again" "mount=OTHER|value=$fake\$|error="

	# The two cases below have no pass condition: what a kept and a reopened file read is the result.
	# The new cgroup gets its own limit, so a reading shows which of the two cgroups it came from.
	# The descriptors stay those taken at the start, so each case leaves them on the cgroup it replaced.
	sec "4. renamed: the directory renamed, a new one made under its name with limit $replaced, the probe moved into it"
	if mv "$cg" "$cg.old" 2>&1; then
		mkdir "$cg"
		echo "$replaced" >"$cg/$limit"
		echo "$pid" >"$cg/cgroup.procs"
		echo "/proc/$pid/cgroup: $(grep -E '^0::|memory' "/proc/$pid/cgroup")"
		phase renamed

		# The same state as a cgroup removed and made again: the kept descriptors are on a removed cgroup,
		# and the process is in a new one under the old path.
		sec "5. remade: the renamed cgroup removed"
		rmdir "$cg.old"
	else
		echo "the kernel refused to rename a cgroup directory"

		sec "5. remade: the probe moved to the root, the cgroup removed and made again with limit $replaced, the probe moved back"
		echo "$pid" >"$base/cgroup.procs"
		rmdir "$cg"
		mkdir "$cg"
		echo "$replaced" >"$cg/$limit"
		echo "$pid" >"$cg/cgroup.procs"
	fi
	echo "/proc/$pid/cgroup: $(grep -E '^0::|memory' "/proc/$pid/cgroup")"
	phase remade

	return "$failed"
}

case ${1:-} in
mountid | cost | descriptors) "$1" ;;
padded) padded "$2" ;;
*)
	sed -n '5,12s/^# \?//p' "$0" >&2
	exit 2
	;;
esac
