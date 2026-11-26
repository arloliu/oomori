#!/usr/bin/env bash
# Runs as root inside the guest.
# Prints the memory cgroup of one process as the node sees it: every level from its own up to the root.
#
# Usage: walk.sh PID
set -euo pipefail

pid=$1
if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	p=$(awk -F: '$1 == 0 { print $3 }' "/proc/$pid/cgroup")
	limit=memory.max
	usage=memory.current
else
	base=/sys/fs/cgroup/memory
	p=$(awk -F: '$2 ~ /(^|,)memory(,|$)/ { print $3 }' "/proc/$pid/cgroup")
	limit=memory.limit_in_bytes
	usage=memory.usage_in_bytes
fi

# The root of the cgroup v2 hierarchy has neither file; that is expected and printed as absent.
# A file missing anywhere else, or one that exists and cannot be read, must stay visible.
value() {
	if [ -e "$1" ]; then
		cat "$1" 2>/dev/null || echo UNREADABLE
	elif [ -z "${p%/}" ] && [ "$base" = /sys/fs/cgroup ]; then
		echo absent
	else
		echo MISSING
	fi
}

path=$p
limits=
while :; do
	d=$base${p%/}
	l=$(value "$d/$limit")
	echo "${p:-/} $limit=$l $usage=$(value "$d/$usage")"
	limits=$limits${limits:+,}$l
	[ -z "${p%/}" ] && break
	p=${p%/*}
done
echo "SUMMARY node path=$path limits=$limits"
