#!/usr/bin/env bash
# Runs as root inside the guest, next to the oom probe; vm.sh builds and pushes it.
# Each run is the probe in a new systemd scope with a memory limit.
# A run counts as killed when the probe died of SIGKILL and the kernel's oom_kill counter rose during it;
# the guest runs nothing else that the kernel could kill.
#
# Usage: oom.sh [-n RUNS] PART...
#
# burst  a burst of buffers in a scope of 256 MiB and of 512 MiB, without the guard and with it
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/oom
runs=50

if [ "$(id -u)" != 0 ]; then
	echo "oom.sh has to run as root" >&2
	exit 1
fi
if [ ! -x "$probe" ]; then
	echo "no oom binary beside this script; vm.sh builds and pushes it" >&2
	exit 1
fi

oom_kills() {
	awk '$1 == "oom_kill" { print $2 }' /proc/vmstat
}

# one LABEL LIMIT ARGS...: one run of the probe in a new scope limited to LIMIT; prints one RUN line.
# The last SUMMARY or PROGRESS line of the probe is kept on it, so a killed run still says what it did.
one() {
	local label=$1 limit=$2 before after code out last
	shift 2
	before=$(oom_kills)
	set +e
	out=$(systemd-run --scope --quiet -p MemoryMax="$limit" -p MemoryLimit="$limit" -p MemorySwapMax=0 \
		"$probe" "$@" 2>&1)
	code=$?
	set -e
	after=$(oom_kills)
	last=$(grep -E '^(SUMMARY|PROGRESS) ' <<<"$out" | tail -n 1 || true)
	echo "RUN $label exit=$code oom_kills=$((after - before)) killed=$([ "$code" = 137 ] && [ "$after" -gt "$before" ] && echo 1 || echo 0) $last"
	grep -E '^REJECT ' <<<"$out" | head -n 2 | sed 's/^/  /' || true
}

# many LABEL LIMIT ARGS...: $runs runs of one configuration, then a TALLY line.
many() {
	local label=$1 i killed=0 line
	for i in $(seq "$runs"); do
		line=$(one "$label i=$i" "${@:2}")
		echo "$line"
		grep -q '^RUN .* killed=1 ' <<<"$line" && killed=$((killed + 1))
	done
	echo "TALLY $label runs=$runs killed=$killed"
}

# burst: the workload asks for about three quarters of the limit at once, in buffers of up to an eighth of it,
# and drops each after 100 ms; garbage the runtime has not collected yet comes on top.
burst() {
	local mib size guard
	for mib in 256 512; do
		size=$((mib << 17))
		for guard in none enforce; do
			many "burst limit=${mib}M guard=$guard" "${mib}M" \
				-workload burst -guard "$guard" -workers 8 -size "$size" -hold 100ms -duration 5s
		done
	done
}

describe() {
	echo "kernel $(uname -r), $(nproc) processors, $(awk '/MemTotal/ { print $2 " kB" }' /proc/meminfo)"
	if [ -f /sys/fs/cgroup/cgroup.controllers ]; then echo "cgroup v2"; else echo "cgroup v1"; fi
	echo "swap: $(awk 'NR > 1' /proc/swaps | wc -l) devices"
}

if [ "${1:-}" = -n ]; then
	runs=$2
	shift 2
fi
[ $# -gt 0 ] || {
	sed -n '7,9s/^# \?//p' "$0" >&2
	exit 2
}
describe
for p in "$@"; do
	case $p in
	burst) ;;
	*) echo "unknown part $p" >&2; exit 2 ;;
	esac
	echo "== $p"
	"$p"
done
