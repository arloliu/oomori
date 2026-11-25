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

path=$p
limits=
while :; do
	d=$base${p%/}
	l=$(cat "$d/$limit" 2>/dev/null || echo absent)
	echo "${p:-/} $limit=$l $usage=$(cat "$d/$usage" 2>/dev/null || echo absent)"
	limits=$limits${limits:+,}$l
	[ -z "${p%/}" ] && break
	p=${p%/*}
done
echo "SUMMARY node path=$path limits=$limits"
