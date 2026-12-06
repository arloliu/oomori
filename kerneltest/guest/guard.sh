#!/usr/bin/env bash
# Runs inside the guest, next to the guard probe, and uses sudo to start each run in a scope of its own.
# Each run is a transient systemd scope with a memory limit, so the guard reads a cgroup with a limit,
# on cgroup v1 and v2 alike.
#
# Usage: guard.sh [cost] [burst] [stall] [degraded] [unhelpful] [deep] [rename] [controller] [quota];
#        with no argument, the first four.
#
# cost      the processor time of a guard alone, at 100 ms and 250 ms, beside a control without a guard
# burst     reservations of 1, 16 and 64 MiB in 4 and 16 goroutines, at both intervals, 15 s each
# stall     16 goroutines of 64 MiB for 150 s, with WithFreeOSMemory off and on, with GOMEMLIMIT and with the cgroup limit only
# degraded  one hour of load, both intervals side by side
# unhelpful 16 goroutines of 128 MiB held 20 s, so that returning memory cannot help, with WithFreeOSMemory off and on
# deep      five cgroup levels, the tightest in the middle: the cost and an hour's load cut to 5 minutes
# rename    the guard's own cgroup replaced under the same path while it runs:
#           renamed away on cgroup v1, removed and made again on cgroup v2, and the process moved into the new one
# controller a cgroup v2 level that gains the memory controller and a limit while the guard runs in it:
#           seen from the host's mount, and from the root of a cgroup namespace on a mount of its own
# quota     1, 6 and 10 guards in one scope held to 30% of a processor, the quota Kubernetes sets for a limit of 300m:
#           their processor time and the throttling at 100 ms and 500 ms, their freshness with the quota kept busy,
#           and how long debug.FreeOSMemory takes there over a live heap of bytes and of pointers
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/guard
# The guest has 4 GiB; the scope leaves the rest to the node.
scope_limit=2G
limit=$((1536 << 20))

if [ ! -x "$probe" ]; then
	echo "no guard binary beside this script; vm.sh builds and pushes it" >&2
	exit 1
fi

# inscope ARGS...: runs the probe in a new scope with the memory limit.
# MemoryLimit is the name on cgroup v1 and MemoryMax on v2; both are given, and describe shows which one took.
inscope() {
	sudo systemd-run --scope --quiet -p MemoryMax=$scope_limit -p MemoryLimit=$scope_limit "$probe" "$@"
}

describe() {
	echo "kernel $(uname -r), $(nproc) processors, $(awk '/MemTotal/ { print $2 " kB" }' /proc/meminfo)"
	# The scope's own limit, read from inside it, shows that the limit applies on this cgroup version.
	sudo systemd-run --scope --quiet -p MemoryMax=$scope_limit -p MemoryLimit=$scope_limit sh -c '
		cat /proc/self/cgroup
		path=$(sed -n "s/^[0-9]*:memory:\(.*\)/\1/p" /proc/self/cgroup)
		if [ -n "$path" ]; then
			echo "limit $(cat /sys/fs/cgroup/memory$path/memory.limit_in_bytes)"
		else
			echo "limit $(cat /sys/fs/cgroup$(sed -n "s/^0:://p" /proc/self/cgroup)/memory.max)"
		fi'
}

# The control without a goroutine is the runtime alone; with two, the wake-ups of the sampler and the watchdog.
cost() {
	inscope -mode control -tickers 0 -duration 30s
	for interval in 100ms 250ms; do
		inscope -mode control -tickers 2 -interval $interval -duration 30s
		inscope -mode idle -interval $interval -duration 30s
	done
}

burst() {
	for interval in 100ms 250ms; do
		for size in 1048576 16777216 67108864; do
			for workers in 4 16; do
				inscope -mode burst -interval $interval -size $size -workers $workers -duration 15s -limit $limit
			done
		done
	done
}

stall() {
	for free in false true; do
		inscope -mode burst -size 67108864 -workers 16 -duration 150s -limit $limit -free=$free
		inscope -mode burst -size 67108864 -workers 16 -duration 150s -limit 0 -free=$free
	done
}

# One processor of the two is kept busy, as half the machine was on the development machine.
degraded() {
	inscope -mode degraded -interval 100ms -duration 1h -workers 8 -spinners 1 >"$dir/degraded-100ms.txt" 2>&1 &
	inscope -mode degraded -interval 250ms -duration 1h -workers 8 -spinners 1 >"$dir/degraded-250ms.txt" 2>&1 &
	wait
	grep -v '^progress' "$dir/degraded-100ms.txt" "$dir/degraded-250ms.txt"
}

# The buffers are live while they are held, so a call to return memory finds nothing to return,
# and the guard spaces its calls further each time; the collections show how many it made.
unhelpful() {
	for free in false true; do
		inscope -mode burst -size 134217728 -workers 16 -hold 20s -duration 150s -limit $limit -free=$free
	done
}

# deep: /, oomori.slice, oomori-a.slice, oomori-a-b.slice and the scope; the limit is on oomori-a.slice.
deep() {
	local unit=(--slice oomori-a-b.slice -p "MemoryMax=$scope_limit" -p "MemoryLimit=$scope_limit")
	sudo systemctl start oomori-a-b.slice
	sudo systemctl set-property --runtime oomori-a.slice MemoryMax=1536M MemoryLimit=1536M
	sudo systemd-run --scope --quiet "${unit[@]}" "$probe" -mode idle -interval 100ms -duration 30s
	sudo systemd-run --scope --quiet "${unit[@]}" "$probe" -mode degraded -interval 100ms -duration 5m -workers 8 -spinners 1 |
		grep -v '^progress'
	sudo systemctl stop oomori-a-b.slice oomori-a.slice oomori.slice
}

# rename: the scope has 384 MiB; the cgroup that replaces it has 320 MiB, so what the guard reads tells the two apart.
rename() {
	local out=$dir/rename-watch.txt pid cg base
	# shellcheck disable=SC2024 # the file is the user's, beside the script
	sudo systemd-run --scope --quiet --unit oomori-rename -p MemoryMax=384M -p MemoryLimit=384M \
		"$probe" -mode watch -duration 12s >"$out" 2>&1 &
	until grep -q READY "$out" 2>/dev/null; do sleep 0.1; done
	pid=$(pgrep -f "^$probe -mode watch")
	if grep -q '^0::' "/proc/$pid/cgroup" && [ -f /sys/fs/cgroup/cgroup.controllers ]; then
		cg=/sys/fs/cgroup$(sed -n 's/^0:://p' "/proc/$pid/cgroup")
		base=memory.max
	else
		cg=/sys/fs/cgroup/memory$(sed -n 's/^[0-9]*:memory://p' "/proc/$pid/cgroup")
		base=memory.limit_in_bytes
	fi
	echo "cgroup $cg, $(cat "$cg/$base")"
	sleep 3
	if sudo mv "$cg" "$cg.old" 2>&1; then
		echo "renamed to $cg.old; a new cgroup made under the name, and the process moved into it"
		sudo mkdir "$cg"
		echo 335544320 | sudo tee "$cg/$base" >/dev/null
		echo "$pid" | sudo tee "$cg/cgroup.procs" >/dev/null
		sleep 3
		echo "the old cgroup removed"
		sudo rmdir "$cg.old"
	else
		echo "the rename was refused; the cgroup is removed and made again, and the process moved back into it"
		# The root, since cgroup v2 keeps processes out of a cgroup whose children have controllers.
		echo "$pid" | sudo tee "${cg%%/system.slice/*}/cgroup.procs" >/dev/null
		# systemd removes the scope once it is empty, and may already have.
		sudo rmdir "$cg" 2>/dev/null || echo "systemd had removed it"
		sudo mkdir "$cg"
		echo 335544320 | sudo tee "$cg/$base" >/dev/null
		echo "$pid" | sudo tee "$cg/cgroup.procs" >/dev/null
	fi
	grep '' "/proc/$pid/cgroup" | grep -E '^0::|memory'
	wait
	cat "$out"
	sudo rmdir "$cg" 2>/dev/null || true
}

# controller: the parent has 384 MiB and passes no controller down, so the process's own level starts without memory files;
# the limit that level then gets is 320 MiB, so the total the guard reads tells the two apart.
# In the second run the process is at the root of a cgroup namespace, on a cgroup mount of its own:
# its level reads like the real root until the files exist, and the parent is not visible.
controller() {
	if [ ! -f /sys/fs/cgroup/cgroup.controllers ]; then
		echo "cgroup v1: a level has no controller to enable"
		return
	fi
	local top=/sys/fs/cgroup/oomori-controller out=$dir/controller-watch.txt view pid ready change failed=0
	local -a run
	# The time since boot in ms: the clock of date is set by the guest's time service while a run goes on.
	now() { awk '{ printf "%d", $1 * 1000 }' /proc/uptime; }
	# tidy ends what is left of a probe and removes the two cgroups; the trap runs it when a step fails.
	tidy() {
		# shellcheck disable=SC2016 # the inner shell expands $0
		if sudo sh -c 'xargs -r kill <"$0/leaf/cgroup.procs"' "$top" 2>/dev/null; then sleep 0.2; fi
		echo -memory | sudo tee "$top/cgroup.subtree_control" >/dev/null 2>&1 || true
		sudo rmdir "$top/leaf" "$top" 2>/dev/null || true
	}
	trap tidy EXIT
	for view in host namespace; do
		echo "-- controller view=$view"
		sudo mkdir -p "$top/leaf"
		echo 402653184 | sudo tee "$top/memory.max" >/dev/null
		echo "before: the parent passes down '$(cat "$top/cgroup.subtree_control")'," \
			"and the leaf has $(find "$top/leaf" -name memory.max | wc -l) memory.max"
		# timeout ends a probe that hangs before its own duration begins.
		run=(timeout 20 "$probe" -mode watch -duration 10s)
		if [ "$view" = namespace ]; then
			# As a container engine does it: the mount of the host goes, and the namespace's own takes its place.
			# shellcheck disable=SC2016 # the inner shell expands $@
			run=(unshare --cgroup --mount sh -c 'umount -l /sys/fs/cgroup && mount -t cgroup2 none /sys/fs/cgroup &&
				grep cgroup2 /proc/self/mountinfo && cat /proc/self/cgroup && exec "$@"' sh "${run[@]}")
		fi
		# shellcheck disable=SC2024,SC2016 # the file is the user's, beside the script; the inner shell expands $$, $0 and $@
		sudo sh -c 'echo $$ >"$0/cgroup.procs" && exec "$@"' "$top/leaf" "${run[@]}" >"$out" 2>&1 &
		pid=$!
		for _ in $(seq 100); do
			if grep -q READY "$out" 2>/dev/null; then break; fi
			sleep 0.05
		done
		if grep -q READY "$out"; then
			ready=$(now)
			sleep 3
			change=$(now)
			echo +memory | sudo tee "$top/cgroup.subtree_control" >/dev/null
			echo 335544320 | sudo tee "$top/leaf/memory.max" >/dev/null
			# The probe's clock starts as it prints READY, and READY is looked for every 50 ms,
			# so the probe's clock is up to about that much ahead of this one.
			echo "changed $((change - ready)) ms after READY was seen, in $(($(now) - change)) ms"
		else
			echo "the probe did not print READY within 5 s"
			failed=1
		fi
		wait "$pid" || {
			echo "the probe ended with status $?"
			failed=1
		}
		cat "$out"
		tidy
	done
	trap - EXIT
	return "$failed"
}

# inquota N SPIN ARGS...: N probes with ARGS in one scope held to 30% of a processor,
# with SPIN 1 beside a loop that keeps the quota busy; prints what each probe prints, then the scope's cpu.stat.
inquota() {
	local n=$1 spin=$2
	shift 2
	# shellcheck disable=SC2016 # the script is for the shell in the scope
	sudo systemd-run --scope --quiet -p CPUQuota=30% -p MemoryMax=$scope_limit -p MemoryLimit=$scope_limit sh -c '
		n=$1 spin=$2 probe=$3
		shift 3
		if [ "$spin" = 1 ]; then
			sh -c "while :; do :; done" &
			s=$!
		fi
		pids=""
		for _ in $(seq "$n"); do
			"$probe" "$@" &
			pids="$pids $!"
		done
		# shellcheck disable=SC2086 # one word per process
		wait $pids
		[ "$spin" = 1 ] && kill "$s"
		v1=$(sed -n "s/^[0-9]*:cpu,cpuacct:\(.*\)/\1/p" /proc/self/cgroup)
		if [ -n "$v1" ]; then
			d=/sys/fs/cgroup/cpu,cpuacct$v1
			echo "CPUSTAT cgroup=$v1 usage_usec=$(($(cat "$d/cpuacct.usage") / 1000)) $(tr "\n" " " <"$d/cpu.stat")"
		else
			d=/sys/fs/cgroup$(sed -n "s/^0:://p" /proc/self/cgroup)
			echo "CPUSTAT cgroup=${d#/sys/fs/cgroup} $(tr "\n" " " <"$d/cpu.stat")"
		fi' sh "$n" "$spin" "$probe" "$@"
}

# quota: the control is the runtime alone in each process, so the difference is what the guards take.
quota() {
	local n interval shape
	for n in 1 6 10; do
		echo "-- n=$n control"
		inquota "$n" 0 -mode control -tickers 0 -duration 120s
		for interval in 100ms 500ms; do
			echo "-- n=$n interval=$interval idle"
			inquota "$n" 0 -mode idle -interval "$interval" -duration 120s
		done
	done
	for n in 1 6 10; do
		for interval in 100ms 500ms; do
			echo "-- n=$n interval=$interval busy"
			inquota "$n" 1 -mode idle -interval "$interval" -duration 120s -poll 50ms
		done
	done
	for shape in bytes pointers; do
		echo "-- free shape=$shape"
		inquota 1 0 -mode free -shape "$shape" -live 134217728 -drop 134217728 -calls 3
	done
}

describe
parts=("$@")
[ ${#parts[@]} -gt 0 ] || parts=(cost burst stall degraded)
for p in "${parts[@]}"; do
	case $p in
	cost | burst | stall | degraded | unhelpful | deep | rename | controller | quota) ;;
	*) echo "unknown part $p" >&2; exit 2 ;;
	esac
	echo "== $p"
	"$p"
done
