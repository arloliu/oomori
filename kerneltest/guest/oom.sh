#!/usr/bin/env bash
# Runs as root inside the guest, next to the oom probe; vm.sh builds and pushes it.
# Each run is the probe in a new systemd scope with a memory limit.
# A run counts as killed when the kernel's oom_kill counter rose during it;
# the guest runs nothing else that the kernel could kill, and a probe it kills exits with 137, or 143 when systemd ends the rest.
#
# Usage: oom.sh [-n RUNS] PART...
#
# burst      a burst of buffers in a scope of 256 MiB and of 512 MiB, without the guard and with it
# parent     the same burst under a slice of 256 MiB, with no limit or 1 GiB on the scope;
#            then in a Docker container under that slice, alone and beside a sibling that holds 96 MiB,
#            and with OOMORI_MEMORY_LIMIT of 256 MiB
# pagecache  256 MiB of page cache in a scope of 256 MiB, then one buffer that fits only once the cache is reclaimed
# twoproc    two processes in one scope of 256 MiB, each with its own guard, bursting at once
# change     the limit lowered while the guard runs, and the process moved to another cgroup:
#            how long until the guard's total follows, at an interval of 100 ms
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/oom
runs=50
image=docker.io/library/busybox:1.36
slice=oomori-oom.slice
if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	v2=1
	limit_file=memory.max
else
	v2=0
	limit_file=memory.limit_in_bytes
fi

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
	if [ "$limit" = docker ]; then
		out=$(docker run --rm "${docker_args[@]}" -v "$probe:/oom:ro" "$image" /oom "$@" 2>&1)
	elif [ "$limit" = slice ]; then
		out=$(systemd-run --scope --quiet --slice "$slice" "${scope_args[@]}" "$probe" "$@" 2>&1)
	elif [ "$limit" = twoproc ]; then
		# shellcheck disable=SC2016 # the script is for the shell in the scope
		out=$(systemd-run --scope --quiet -p MemoryMax=256M -p MemoryLimit=256M -p MemorySwapMax=0 \
			sh -c '"$0" "$@" & a=$!; "$0" "$@" & b=$!; wait $a; ea=$?; wait $b; eb=$?
				echo "EXITS $ea $eb"; [ $ea = 137 ] || [ $eb = 137 ] && exit 137; exit $((ea + eb))' "$probe" "$@" 2>&1)
	else
		out=$(systemd-run --scope --quiet -p MemoryMax="$limit" -p MemoryLimit="$limit" -p MemorySwapMax=0 \
			"$probe" "$@" 2>&1)
	fi
	code=$?
	set -e
	after=$(oom_kills)
	last=$(grep -E '^(SUMMARY|PROGRESS) ' <<<"$out" | tail -n 1 || true)
	grep -E '^(CACHE|EXITS) ' <<<"$out" | sed 's/^/  /' || true
	echo "RUN $label exit=$code oom_kills=$((after - before)) killed=$([ "$after" -gt "$before" ] && echo 1 || echo 0) $last"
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

# parent_slice LIMIT: the slice every scope and container of parent runs under, with LIMIT.
parent_slice() {
	systemctl stop "$slice" 2>/dev/null || true
	systemctl set-property --runtime "$slice" MemoryMax="$1" MemoryLimit="$1"
	systemctl start "$slice"
}

parent() {
	local guard leaf sibling=oomori-oom-sibling burst=(-workload burst -workers 8 -size 33554432 -hold 100ms -duration 5s)
	parent_slice 256M
	for leaf in infinity 1G; do
		scope_args=(-p MemoryMax="$leaf" -p MemoryLimit="$leaf")
		for guard in none enforce; do
			many "parent host slice=256M scope=$leaf guard=$guard" slice "${burst[@]}" -guard "$guard"
		done
	done
	for leaf in none 1g; do
		docker_args=(--cgroup-parent "$slice")
		[ "$leaf" = none ] || docker_args+=(--memory "$leaf")
		for guard in none enforce; do
			many "parent container slice=256M container=$leaf guard=$guard" docker "${burst[@]}" -guard "$guard"
		done
	done
	docker rm -f "$sibling" >/dev/null 2>&1 || true
	docker run -d --name "$sibling" --cgroup-parent "$slice" -v "$probe:/oom:ro" "$image" \
		/oom -workload steady -live 100663296 -workers 1 -size 2 -duration 24h >/dev/null
	sleep 2
	docker_args=(--cgroup-parent "$slice")
	for guard in none enforce; do
		many "parent container slice=256M container=none sibling=96M guard=$guard" docker "${burst[@]}" -guard "$guard"
	done
	docker rm -f "$sibling" >/dev/null
	docker_args=(--cgroup-parent "$slice" -e OOMORI_MEMORY_LIMIT=256Mi)
	for guard in none enforce; do
		many "parent container slice=256M container=none bound=256Mi guard=$guard" docker "${burst[@]}" -guard "$guard"
	done
	systemctl stop "$slice"
}

# The cache is written and read inside the scope, so the scope is charged for it;
# then one request of 96 to 192 MiB, which fits beside the program only once the cache is reclaimed.
pagecache() {
	local guard
	for guard in none enforce; do
		many "pagecache limit=256M cache=256M guard=$guard" 256M \
			-workload burst -guard "$guard" -cache 268435456 -workers 1 -size 201326592 -hold 1s -duration 1ms
	done
}

twoproc() {
	local guard
	for guard in none enforce; do
		many "twoproc limit=256M guard=$guard" twoproc \
			-workload burst -guard "$guard" -workers 4 -size 33554432 -hold 100ms -duration 5s
	done
}

# change_one KIND: the probe in a scope of 512 MiB; after 2 s the limit becomes 384 MiB,
# or the process moves to a cgroup of 320 MiB. Prints how long the guard took to follow.
change_one() {
	local kind=$1 unit=oomori-change out pid target at seen cg path
	out=$(mktemp)
	systemd-run --scope --quiet --unit "$unit" -p MemoryMax=512M -p MemoryLimit=512M \
		"$probe" -guard enforce -watch -workload steady -workers 1 -size 1048576 -duration 5s >"$out" 2>&1 &
	until pid=$(pgrep -f "^$probe -guard enforce -watch"); do sleep 0.05; done
	sleep 2
	if [ "$kind" = limit ]; then
		target=402653184
		at=$(date +%s%3N)
		systemctl set-property --runtime "$unit.scope" MemoryMax=384M MemoryLimit=384M
	else
		target=335544320
		if [ "$v2" = 1 ]; then cg=/sys/fs/cgroup/oomori-moved; else cg=/sys/fs/cgroup/memory/oomori-moved; fi
		mkdir -p "$cg"
		echo "$target" >"$cg/$limit_file"
		at=$(date +%s%3N)
		echo "$pid" >"$cg/cgroup.procs"
	fi
	wait
	seen=$(awk -v t="$target" -v at="$at" '$1 == "TOTAL" { split($2, a, "="); split($3, b, "="); if (b[2] == t && a[2] >= at) { print a[2]; exit } }' "$out")
	path=$(grep -m1 '^SUMMARY' "$out" | cut -c1-80)
	echo "CHANGE kind=$kind changed_at=$at followed_ms=$([ -n "$seen" ] && echo $((seen - at)) || echo never) $path"
	rm -f "$out"
	[ "$kind" = limit ] || { rmdir "$cg" 2>/dev/null || true; }
}

change() {
	local i kind
	for kind in limit move; do
		for i in $(seq "$runs"); do
			change_one "$kind"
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
	sed -n '7,15s/^# \?//p' "$0" >&2
	exit 2
}
describe
for p in "$@"; do
	case $p in
	burst | parent | pagecache | twoproc | change) ;;
	*) echo "unknown part $p" >&2; exit 2 ;;
	esac
	echo "== $p"
	"$p"
done
