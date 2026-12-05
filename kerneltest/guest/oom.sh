#!/usr/bin/env bash
# Runs as root inside the guest, next to the oom probe; vm.sh builds and pushes it.
# Each run is the probe in a new systemd scope with a memory limit.
# A run counts as killed when the kernel's oom_kill counter rose during it;
# the guest runs nothing else that the kernel could kill, and a probe it kills exits with 137, or 143 when systemd ends the rest.
#
# Usage: oom.sh [-n RUNS] [-gate] PART...
#
# -gate      a gate: each enforced cell stops at its first kill, and each other cell runs once
#
# burst      a burst of buffers in a scope of 256 MiB and of 512 MiB, without the guard and with it
# parent     the same burst under a slice of 256 MiB, with no limit or 1 GiB on the scope;
#            then in a Docker container under that slice, alone and beside a sibling that holds 96 MiB,
#            and with OOMORI_MEMORY_LIMIT of 256 MiB
# pagecache  256 MiB of page cache in a scope of 256 MiB, then one buffer that fits only once the cache is reclaimed
# twoproc    two processes in one scope of 256 MiB, each with its own guard, bursting at once;
#            then each with GOMEMLIMIT at 40% of the limit and a margin of 5%
# change     the limit lowered while the guard runs, and the process moved to another cgroup:
#            how long until the guard's total follows, at an interval of 100 ms
# sweep      GOMEMLIMIT at 75, 80 and 85% against a margin of 10, 15 and 20%: the kill rate of the burst,
#            and the false rejections, in shadow, of a burst that fits;
#            sweepgl=0.85 sweepm=0.2 before it runs that pair alone
# steady     128 MiB live in a scope of 256 MiB and garbage, as fast as it goes and at 200 MiB/s:
#            throughput and false rejections, at the default margin and at 50%
# gomemlimit the burst with GOMEMLIMIT unset, then set to half the limit 2 s into the run
# unwritten  a reservation released before its memory was written, then a second one: how often it is over-admitted,
#            with GOMEMLIMIT unset, set, and set while a sibling's usage makes the cgroup the tighter term
# pressure   cgroup v2 only: a container under a slice of 256 MiB it cannot see grows until it is killed,
#            printing its memory.pressure
# retain     buffers kept under GOMEMLIMIT, alone and beside a sibling, GOGC 100 and off; then a kept share that fits
# fixcost    the fitting burst, the paced steady load and the burst that does not fit, for one rule of the guard
# frag       96 MiB kept beside 96 MiB of free heap, in pieces of 256 KiB or in one run, then one request of 80 MiB;
#            then 128 MiB beside 128 MiB in 512 MiB, where the guard makes no call before a request of 270 MiB
# fragcredit the free heap in pieces counted as room: where GOMEMLIMIT binds first, and beside a sibling where the cgroup does
# gap        the steady load with a live heap of bytes and of pointers, paced and flat out: throughput and the collector's time
# alllive    a live heap of pointers that leaves no room for any request, under 30% of a processor:
#            every call to return memory is futile; the calls, the collector's time and pauses, and the throttling
# drop       a cache live at the last collection is dropped, then a request that fits only once it is returned:
#            how long until it is admitted, by TryReserve and by Reserve, under GOGC 100 and off;
#            then a cache of 640 MiB in 1 GiB held for 100 s first, past the calls that find it live
# lead       a queue that grows at 10, 50 and 200 MiB/s in 1 GiB under one processor, asking by CanAllocate:
#            how long from the level low to the first refusal
# reclaim    192 MiB dropped beside 128 MiB live in 1 GiB, as buffers, beside a heap of pointers, and as small objects
#            in one run or every other one; then Reclaim: how long it held its caller and the room it reported,
#            under one processor and under 30% of one
# shedding   three processes in 1 GiB under one processor whose queues grow at 40, 10 and 5 MiB/s:
#            which sheds and how much, on a refusal only and by the level
# cost       ten processes under 30% of a processor sampling every 500 ms, and three under one processor every 100 ms,
#            with heaps that are all live, short of room and not: the cgroup's processor time every 10 s,
#            with guards and with none
# costlong   the cells of cost that are short of room, for 600 s: past the first calls of the net
# costguards the same with guards only, for a build whose control was already run
# reclaimgap Reclaim where a call of the guard's own may have run just before: every other small object dropped,
#            and 192 MiB dropped beside 512 MiB of pointers held all live for 100 s first
# followholder   a process that holds 512 MiB of pointers beside one whose queue grows, in 1 GiB, under 30% of a processor
#                and under one: the fixed GOMEMLIMIT, the same with the margin doubled, and a limit that follows the room
# followconsumer the consumer's burst with two processes, with three, and with a third that starts 2 s in, under the same
#                three limits, each with and without a call to Reclaim after a refusal
# followreserve the cells of followconsumer at the fixed limit with TryReserve
# reclaimpair    the two processes of followconsumer at the fixed limit, asking alone and reserving
# reclaimtrace   reclaimpair with a line at each admission and each return of Reclaim
# pairsizes      the traced pair with 2 and 1 callers in a process, and with requests of a quarter and a sixteenth
# pairlong       the traced pair without Reclaim for 180 s
# pairpause      pairlong with the line each process prints every second, which counts its collections and the guard's calls
# pairheld       the traced pair beside a process that keeps 96 MiB live, with 4 callers of 8 MiB, 2 of 32 MiB and 4 of 32 MiB
# pairheldlong   for 180 s: the reserving pair of 4 callers of 8 MiB beside that process, and of 2 callers of 32 MiB alone
# reclaimone     one process with 8 callers that calls Reclaim after a refusal, asking alone and reserving
# followshed     the three processes of shedding under the fixed limit and under the one that follows
# herd           3 processes under one processor and 10 under 30% of one, in 1 GiB, each with a live heap of nodes,
#                that reserve buffers, hold each one interval and ask again 10 ms after a refusal:
#                what one other process can admit in an interval is within the margin divided by the others;
#                the first 5 runs of each alternate with the same processes without a guard in 2 GiB,
#                paced to what the guard admitted, once that rate is given,
#                and with them in 1 GiB, without a guard, each under its share of 80% of the limit as GOMEMLIMIT
# herdabove      the same with requests that come to 2.5 times the margin over the other processes
# herdpaced      the 10 processes of herd asking at a quarter of what they were admitted, and their control
# cliff          a process that holds a free heap larger than its budget beside processes that fill the container slowly,
#                3 under one processor and 10 under 30% of one: the level of each, sample by sample,
#                with the guard's own calls to return memory and without them
# speedcal       how much one process writes to take the budget of 3 and of 10 processes under 0
# speed          one process that writes that much at half a band of the level low in an interval, at one, at two, and flat out
# speeddrawn     the rows of speed with every process started at its own place in the interval, and one with a wider band of low
# cliffnear      the holder of cliff with a free heap a little smaller than its budget, the others filling at half a band in an interval
# cliffhold      the same holder beside processes that stop where the kernel leaves less room than its budget counts, for 90 s
# queuedrop      a queue of small objects dropped from its oldest end, a tenth and a half of it, then Reclaim:
#                allocated alone and among objects that stay live, under one processor and under 30% of one
# droplate       the cell drop with the cache held 240 s first, so that the net has backed off to 2 minutes
# herdgap        the processes of herd within the bound for 300 s, under each ceiling of the gap between the guard's calls
#                that the lists gap3 and gap10 name, which the probe sets by WithMaxFreeGap;
#                each run is followed by the same processes without a guard in 2 GiB, paced to what its own wrote
# herdidle       the processes of herd without a guard, which allocate nothing and wait 10 ms where a refused caller would,
#                for 300 s: what asking again every 10 ms costs by itself
# gapwaiters     one process whose calls to Reserve follow one another and each wait for a call of the guard,
#                with a quiet time of 200 s in the middle
# gapbursts      one process at the margin for 100 s, quiet for 15 s and for 90 s, then at the margin again: when the guard calls
# gapdrop        the same process, which at the quiet time drops what it keeps and asks for more than fits without it,
#                by TryReserve and by Reserve
# A word ceiling=DURATION sets that variable for every part after it, and ceiling=0 unsets it.
# A word NAME=VALUE among the parts sets a variable of this script, such as a rate of a control.
# consumer   two processes in 256 MiB, each with GOMEMLIMIT at 90% of the limit, that ask by CanAllocate alone
#            or by TryReserve: the kill rate of the burst; then the same with a share of 40% each and a margin of 5%
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/oom
runs=50
gate=0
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
	local label=$1 limit=$2 before after code out last mem cpu
	shift 2
	before=$(oom_kills)
	set +e
	if [ "$limit" = docker ]; then
		out=$(docker run --rm "${docker_args[@]}" -v "$probe:/oom:ro" "$image" /oom "$@" 2>&1)
	elif [ "$limit" = slice ]; then
		out=$(systemd-run --scope --quiet --slice "$slice" "${scope_args[@]}" "$probe" "$@" 2>&1)
	elif [ "$limit" = sibling ]; then
		# The sibling holds 256 MiB and allocates next to nothing more, so its own garbage stays small.
		# shellcheck disable=SC2016 # the script is for the shell in the scope
		out=$(systemd-run --scope --quiet -p MemoryMax=512M -p MemoryLimit=512M -p MemorySwapMax=0 \
			sh -c '"$0" -workload steady -live 268435456 -workers 1 -size 2 -rate 0.01 -duration 60s >/dev/null & s=$!
				sleep 1; "$0" "$@"; e=$?; kill $s; exit $e' "$probe" "$@" 2>&1)
	elif [ "$limit" = twoproc ]; then
		# shellcheck disable=SC2016 # the script is for the shell in the scope
		out=$(systemd-run --scope --quiet -p MemoryMax=256M -p MemoryLimit=256M -p MemorySwapMax=0 \
			sh -c '"$0" "$@" & a=$!; "$0" "$@" & b=$!; wait $a; ea=$?; wait $b; eb=$?
				echo "EXITS $ea $eb"; [ $ea = 137 ] || [ $eb = 137 ] && exit 137; exit $((ea + eb))' "$probe" "$@" 2>&1)
	elif [[ $limit = quota* ]]; then
		# 30% of a processor, the CFS quota of a CPU limit of 300m, and 256 MiB,
		# or the memory and the quota that follow as "quota:1G:100%"; the scope's cpu.stat after the probe.
		IFS=: read -r _ mem cpu <<<"$limit"
		mem=${mem:-256M}
		# shellcheck disable=SC2016 # the script is for the shell in the scope
		out=$(systemd-run --scope --quiet -p CPUQuota="${cpu:-30%}" -p MemoryMax="$mem" -p MemoryLimit="$mem" -p MemorySwapMax=0 \
			sh -c '"$0" "$@"; e=$?
				v1=$(sed -n "s/^[0-9]*:cpu,cpuacct:\(.*\)/\1/p" /proc/self/cgroup)
				if [ -n "$v1" ]; then
					d=/sys/fs/cgroup/cpu,cpuacct$v1
					echo "CPUSTAT usage_usec=$(($(cat "$d/cpuacct.usage") / 1000)) $(tr "\n" " " <"$d/cpu.stat")"
				else
					echo "CPUSTAT $(tr "\n" " " <"/sys/fs/cgroup$(sed -n "s/^0:://p" /proc/self/cgroup)/cpu.stat")"
				fi
				exit $e' "$probe" "$@" 2>&1)
	else
		out=$(systemd-run --scope --quiet -p MemoryMax="$limit" -p MemoryLimit="$limit" -p MemorySwapMax=0 \
			"$probe" "$@" 2>&1)
	fi
	code=$?
	set -e
	after=$(oom_kills)
	last=$(grep -E '^(SUMMARY|PROGRESS) ' <<<"$out" | tail -n 1 || true)
	grep -E '^(P[0-9]+ )?(CACHE|EXITS|UNWRITTEN|GOMEMLIMIT|FRAG|DROP|CPUSTAT|QUEUE|SHED|CPUWIN|CHILD|SUMMARY|LIMIT|FOLLOW|ADMIT|RECLAIM'"$keep_more"') ' <<<"$out" |
		grep -v '^SUMMARY ' | sed 's/^/  /' || true
	if [ "$after" -gt "$before" ]; then
		# The kernel's report of the last kill: what the cgroup used, and what the killed task held.
		dmesg | awk '/invoked oom-killer/ { n = 0 } { l[n++] = $0 } END { for (i = 0; i < n; i++) print l[i] }' |
			grep -E 'memory: usage|oom-kill:|Killed process|[[:space:]]oom$' | sed 's/^/  KERNEL /' || true
	fi
	echo "RUN $label exit=$code oom_kills=$((after - before)) killed=$([ "$after" -gt "$before" ] && echo 1 || echo 0) $last"
	grep -E '^REJECT ' <<<"$out" | head -n 2 | sed 's/^/  /' || true
}

# field NAME LINE: the value of NAME= on LINE, or 0.
field() {
	local v
	v=$(grep -oE "(^| )$1=[^ ]*" <<<"$2" | head -n 1 | cut -d= -f2)
	echo "${v:-0}"
}

# many LABEL LIMIT ARGS...: $runs runs of one configuration, then a TALLY line
# with the kills and the sums of the requests, rejections and false rejections, and the mean throughput.
many() {
	local label=$1 i n=$runs killed=0 line run requests=0 rejected=0 false=0 mibs=0 over=0
	[ "$gate" = 1 ] && [[ $label != *guard=enforce* ]] && [[ $label != *guard=query* ]] && n=1
	for i in $(seq "$n"); do
		line=$(one "$label i=$i" "${@:2}")
		echo "$line"
		run=$(grep '^RUN ' <<<"$line")
		grep -q ' killed=1 ' <<<"$run" && killed=$((killed + 1))
		requests=$((requests + $(field requests "$run")))
		rejected=$((rejected + $(field rejected "$run")))
		false=$((false + $(field false_rejections "$run")))
		mibs=$(awk -v a="$mibs" -v b="$(field mib_per_s "$run")" 'BEGIN { print a + b }')
		grep -q 'second_admitted=true' <<<"$line" && over=$((over + 1))
		[ "$gate" = 1 ] && [ "$killed" -gt 0 ] && break
	done
	echo "TALLY $label runs=$i killed=$killed requests=$requests rejected=$rejected false_rejections=$false" \
		"mean_mib_per_s=$(awk -v a="$mibs" -v n="$i" 'BEGIN { printf "%.1f", a / n }') over_admitted=$over"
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
	# Each process with its own share of the limit as GOMEMLIMIT, and a margin small beside the share.
	many "twoproc limit=256M gomemlimit=0.4 margin=0.05 guard=enforce" twoproc \
		-workload burst -guard enforce -gomemlimit 0.4 -margin 0.05 -workers 4 -size 33554432 -hold 100ms -duration 5s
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

sweep() {
	local gl m
	# The lists are split into words on purpose: sweepgl and sweepm name the pairs to run.
	# shellcheck disable=SC2086
	for gl in ${sweepgl:-0.75 0.8 0.85}; do
		many "sweep fit gomemlimit=$gl guard=none" 256M \
			-workload burst -guard none -gomemlimit "$gl" -workers 4 -size 25165824 -hold 100ms -duration 5s
		# shellcheck disable=SC2086
		for m in ${sweepm:-0.1 0.15 0.2}; do
			many "sweep kill gomemlimit=$gl margin=$m guard=enforce" 256M \
				-workload burst -guard enforce -gomemlimit "$gl" -margin "$m" -workers 8 -size 33554432 -hold 100ms -duration 5s
			many "sweep fit gomemlimit=$gl margin=$m" 256M \
				-workload burst -guard shadow -hits own -gomemlimit "$gl" -margin "$m" -workers 4 -size 25165824 -hold 100ms -duration 5s
		done
	done
}

steady() {
	local guard m
	local load=(-workload steady -live 134217728 -gomemlimit 0.9 -workers 2 -size 1048576 -duration 5s)
	local rate
	for rate in 0 200; do
		many "steady rate=$rate guard=none" 256M "${load[@]}" -rate "$rate" -guard none
		for m in 0.2 0.5; do
			for guard in enforce shadow; do
				many "steady rate=$rate margin=$m guard=$guard" 256M "${load[@]}" -rate "$rate" -guard "$guard" -hits own -margin "$m"
			done
		done
	done
}

gomemlimit() {
	local guard
	for guard in none enforce; do
		many "gomemlimit unset then 0.5 guard=$guard" 256M \
			-workload burst -guard "$guard" -gomemlimit-later 0.5 -later-at 2s -workers 8 -size 33554432 -hold 100ms -duration 5s
	done
}

unwritten() {
	local first
	for first in false true; do
		many "unwritten gomemlimit=unset write_first=$first" 256M -workload unwritten -guard enforce -size 125829120 -write-first="$first"
		many "unwritten gomemlimit=0.9 write_first=$first" 256M -workload unwritten -guard enforce -gomemlimit 0.9 -size 125829120 -write-first="$first"
		many "unwritten sibling=256M limit=512M gomemlimit=0.9 write_first=$first" sibling \
			-workload unwritten -guard enforce -gomemlimit 0.9 -size 125829120 -write-first="$first"
	done
}

# retain: buffers kept for the whole run under GOMEMLIMIT, which grow until killed without the guard;
# in a scope of its own and beside a sibling, with GOGC at 100 and off; then a kept share that fits, with garbage beside it.
retain() {
	local gogc guard where
	local load=(-workload burst -keep 1 -gomemlimit 0.9 -workers 4 -size 8388608 -hold 0s -duration 5s)
	for gogc in 100 off; do
		for guard in none enforce; do
			for where in 256M sibling; do
				many "retain where=$where gomemlimit=0.9 gogc=$gogc guard=$guard" "$where" "${load[@]}" -gogc "$gogc" -guard "$guard"
			done
		done
	done
	for guard in none shadow; do
		many "retain fit limit=256M gomemlimit=0.85 keep=0.5 rate=40 guard=$guard" 256M -workload burst -guard "$guard" -hits own \
			-keep 0.5 -rate 40 -gomemlimit 0.85 -workers 2 -size 4194304 -hold 0s -duration 5s
	done
}

# fixcost: the fitting burst, the paced steady load and the burst that does not fit of plan 004, for one rule.
fixcost() {
	local m
	for m in 0.1 0.2; do
		many "sweep fit gomemlimit=0.85 margin=$m" 256M \
			-workload burst -guard shadow -hits own -gomemlimit 0.85 -margin "$m" -workers 4 -size 25165824 -hold 100ms -duration 5s
	done
	local load=(-workload steady -live 134217728 -gomemlimit 0.9 -workers 2 -size 1048576 -duration 5s -rate 200 -hits own -margin 0.2)
	many "steady rate=200 margin=0.2 guard=enforce" 256M "${load[@]}" -guard enforce
	many "steady rate=200 margin=0.2 guard=shadow" 256M "${load[@]}" -guard shadow
	many "burst limit=256M guard=enforce" 256M -workload burst -guard enforce -workers 8 -size 33554432 -hold 100ms -duration 5s
}

# gap: the steady load of 128 MiB live, as bytes and as a list of pointers the collector walks, paced to 200 MiB/s and flat out.
# Flat out is killed without the guard, and shadow allocates regardless, so flat out runs enforcing only.
gap() {
	local heap rate guard
	for heap in bytes pointers; do
		local load=(-workload steady -live 134217728 -gomemlimit 0.9 -workers 2 -size 1048576 -duration 5s -hits own -margin 0.2)
		[ "$heap" = pointers ] && load+=(-live-pointers)
		for rate in 200 0; do
			for guard in none enforce shadow; do
				[ "$rate" = 0 ] && [ "$guard" != enforce ] && continue
				many "gap heap=$heap rate=$rate guard=$guard" 256M "${load[@]}" -rate "$rate" -guard "$guard"
			done
		done
	done
}

# fragcredit: a request larger than the cgroup's room that only the free heap in pieces makes fit.
# In 512 MiB with GOMEMLIMIT at 85%, the runtime has to return the pieces before it grows past the limit, which is below the cgroup's;
# beside the sibling, with GOMEMLIMIT at 90% of 512 MiB, nothing makes it, so the cgroup takes what the runtime maps.
fragcredit() {
	local il
	for il in true false; do
		many "fragcredit limit=512M gomemlimit=0.85 interleave=$il guard=enforce guard_free=false" 512M -workload frag -guard enforce \
			-guard-free=false -gomemlimit 0.85 -live 199229440 -size 262144 -request 141557760 -interleave="$il"
		many "fragcredit where=sibling gomemlimit=0.9 margin=0.05 interleave=$il guard=enforce" sibling -workload frag -guard enforce \
			-gomemlimit 0.9 -margin 0.05 -live 67108864 -size 262144 -request 157286400 -interleave="$il"
	done
}

# frag: in a scope of 256 MiB, 96 MiB kept in pieces of 256 KiB and as many dropped and collected, then one request of 80 MiB.
# The free heap holds the request only when it is in one run; in pieces the runtime maps more, unless GOMEMLIMIT makes it return them.
frag() {
	local lim il guard
	for lim in 0 0.85; do
		for il in true false; do
			for guard in none enforce; do
				many "frag gomemlimit=$lim interleave=$il guard=$guard" 256M -workload frag -guard "$guard" -gomemlimit "$lim" \
					-live 100663296 -size 262144 -request 83886080 -interleave="$il"
			done
		done
	done
	# The guard returns the free heap before the request when it may; without the calls the free heap stays.
	for il in true false; do
		many "frag gomemlimit=0 interleave=$il guard=enforce guard_free=false" 256M -workload frag -guard enforce -guard-free=false \
			-live 100663296 -size 262144 -request 83886080 -interleave="$il"
	done
	# In 512 MiB, 128 MiB kept beside 128 MiB free: the room exceeds what the heap could give back, so the guard makes no call,
	# and a request of 270 MiB fits the room only if the free heap holds it.
	for il in true false; do
		many "frag limit=512M gomemlimit=0 interleave=$il guard=enforce" 512M -workload frag -guard enforce \
			-live 134217728 -size 262144 -request 283115520 -interleave="$il"
	done
}

# The container has a cgroup namespace of its own, the default on cgroup v2, so the slice's limit is not visible in it.
# alllive: 192 MiB live as a list of nodes in 256 MiB under 300m, and requests of 64 to 128 MiB the room never holds,
# so no request allocates and nothing is garbage; the calls to return memory over 3 minutes are all futile.
alllive() {
	local gogc
	for gogc in 100 off; do
		many "alllive gogc=$gogc" quota -workload steady -live 201326592 -live-pointers -workers 1 -size 134217728 \
			-duration 180s -guard enforce -margin 0.05 -gogc "$gogc"
	done
	# The same in 1 GiB, where a call costs four times as much: 768 MiB live and requests of 256 to 512 MiB.
	many "alllive limit=1G gogc=100" quota:1G -workload steady -live 805306368 -live-pointers -workers 1 -size 536870912 \
		-duration 180s -guard enforce -margin 0.05 -gogc 100
}

# drop: 160 MiB in pieces of 1 MiB, live at a collection, dropped in 256 MiB; then a request of 128 MiB,
# which fits only once the cache is returned; at most 150 s.
drop() {
	local wait gogc
	for gogc in 100 off; do
		for wait in try reserve; do
			many "drop gogc=$gogc wait=$wait" 256M -workload drop -live 167772160 -size 1048576 -request 134217728 \
				-duration 150s -guard enforce -margin 0.05 -gogc "$gogc" -wait "$wait"
		done
	done
	for wait in try reserve; do
		# In 1 GiB, where what the sampler itself drops in 30 s is under a hundredth of the total and the calls do not help.
		many "drop gogc=100 wait=$wait hold=100s" 1G -workload drop -live 671088640 -size 1048576 -request 536870912 \
			-duration 150s -guard enforce -margin 0.05 -gogc 100 -wait "$wait" -hold-cache 100s
	done
}

# lead: the queue stops at its first refusal. GOMEMLIMIT at 90% of the limit, as the first consumer sets it,
# and the guard's defaults: the level is low under a tenth of the total.
lead() {
	local rate size
	for rate in 10 50 200; do
		for size in 65536 1048576; do
			many "lead rate=$rate size=$size" quota:1G:100% -workload queue -guard query -gomemlimit 0.9 \
				-rate "$rate" -size "$size" -shed-step 0 -duration 150s
		done
	done
}

# reclaim: the collection walks what is kept, so the heap of pointers is the costly one;
# the small objects are nodes of 64 bytes, and every other one dropped leaves no page free.
reclaim() {
	local cpu kind
	for cpu in 100% 30%; do
		for kind in bytes small small-interleaved; do
			many "reclaim cpu=$cpu kept=bytes dropped=$kind" "quota:1G:$cpu" -workload shed -guard query -gomemlimit 0.9 \
				-live 134217728 -shed 201326592 -size 1048576 -shed-kind "$kind" -duration 120s
		done
		many "reclaim cpu=$cpu kept=pointers dropped=bytes" "quota:1G:$cpu" -workload shed -guard query -gomemlimit 0.9 \
			-live 134217728 -live-pointers -shed 201326592 -size 1048576 -shed-kind bytes -duration 120s
	done
	# 256 MiB as every other of 512 MiB of small objects leaves the guard critical before the drop,
	# so its own call ran first and Reclaim comes inside the gap after it.
	many "reclaim cpu=30% kept=bytes dropped=small-interleaved tight" quota:1G:30% -workload shed -guard query -gomemlimit 0.9 \
		-live 134217728 -shed 268435456 -size 1048576 -shed-kind small-interleaved -duration 120s
}

# shedding: the queues together grow by 55 MiB/s, so the container is short of room within 15 s and stays so.
shedding() {
	local level
	for level in false true; do
		many "shedding use_level=$level guard=query" quota:1G:100% -workload queue -guard query -gomemlimit 0.9 \
			-size 65536 -shed-step 0.1 -duration 90s -use-level="$level" -spawn "rate=40;rate=10;rate=5" -cpu-window 10s
	done
}

# cost_cell LABEL QUOTA N INTERVAL LIVE: N processes that each keep LIVE bytes as a list of nodes and ask ten times a second
# for a size no budget holds, with guards and, as the control, with none.
# A request is between half of -size and all of it, so half of it is more than the scope's limit.
cost_cell() {
	local label=$1 quota=$2 n=$3 interval=$4 live=$5 guard spawn i
	spawn=gogc=100
	for i in $(seq 2 "$n"); do spawn="$spawn;gogc=100"; done
	for guard in $cost_guards; do
		many "cost $label guard=$guard" "$quota" -workload steady -guard "$guard" -gomemlimit 0.9 -interval "$interval" \
			-live "$live" -live-pointers -workers 1 -size 4294967296 -backoff 100ms -duration "$cost_duration" \
			-spawn "$spawn" -cpu-window 10s
	done
}
cost_guards="query idle"
cost_duration=120s

# cost: short of room, each guard's net asks for a call every 30 s; with room no guard calls, and the cost is the sampling.
cost() {
	local saved=$runs
	[ "$runs" -gt 3 ] && runs=3
	cost_cell "stress short" quota:1G:30% 10 500ms 83886080
	cost_cell "stress room" quota:1G:30% 10 500ms 50331648
	cost_cell "normal short" quota:1G:100% 3 100ms 268435456
	cost_cell "normal room" quota:1G:100% 3 100ms 167772160
	runs=$saved
}

# costlong: the net's second call comes a minute after its first and the Go runtime's own collection after two,
# so 120 s shows neither.
costlong() {
	local saved=$runs
	[ "$runs" -gt 2 ] && runs=2
	cost_duration=600s
	cost_cell "stress short" quota:1G:30% 10 500ms 83886080
	cost_cell "normal short" quota:1G:100% 3 100ms 268435456
	cost_duration=120s
	runs=$saved
}

costguards() {
	cost_guards=query
	costlong
	cost_guards="query idle"
}

# reclaimgap: the cells of reclaim where Reclaim was refused, and one where the guard's calls for the net come first:
# 704 MiB all live in 1 GiB leave less room than the heap, so the net calls, and cannot help, until the drop.
reclaimgap() {
	local cpu
	for cpu in 100% 30%; do
		many "reclaim cpu=$cpu kept=bytes dropped=small-interleaved" "quota:1G:$cpu" -workload shed -guard query -gomemlimit 0.9 \
			-live 134217728 -shed 201326592 -size 1048576 -shed-kind small-interleaved -duration 120s
		many "reclaim cpu=$cpu kept=pointers dropped=bytes held=100s" "quota:1G:$cpu" -workload shed -guard query -gomemlimit 0.9 \
			-live 536870912 -live-pointers -shed 201326592 -size 1048576 -shed-kind bytes -hold-cache 100s -duration 120s
	done
	many "reclaim cpu=30% kept=bytes dropped=small-interleaved tight" quota:1G:30% -workload shed -guard query -gomemlimit 0.9 \
		-live 134217728 -shed 268435456 -size 1048576 -shed-kind small-interleaved -duration 120s
}

# follow_flags ARM: the flags of one limit of plan 010.
# wide is the control: the fixed limit with the margin the guard has under follow, where it subtracts its margin twice.
follow_flags() {
	case $1 in
	fixed | reserve) ;;
	wide) echo "-margin 0.4" ;;
	follow) echo "-follow" ;;
	esac
}

# followholder: what the holder has plus the room of the cgroup is the limit less what the grower has,
# so the limit that follows pushes the holder towards its live heap as the queue grows.
followholder() {
	local cpu cores arm saved=$runs
	[ "$runs" -gt 3 ] && runs=3
	for cpu in 30% 100%; do
		cores=1
		[ "$cpu" = 30% ] && cores=0.3
		for arm in fixed wide follow; do
			# shellcheck disable=SC2046 # the flags of the arm are words
			many "follow holder cpu=$cpu arm=$arm" "quota:1G:$cpu" -guard query -gomemlimit 0.9 -duration 120s -cpu-window 10s \
				-follow-cores "$cores" $(follow_flags "$arm") \
				-spawn "workload=steady live=536870912 live-pointers=true workers=1 size=1048576 rate=5;workload=queue size=65536 rate=20 shed-step=0.1 use-level=true"
		done
	done
	runs=$saved
}

follow_arms="fixed wide follow"
follow_kinds="two three late"
pair_workers=4
pair_size=33554432
pair_duration=5s
pair_trace=false
pair_reclaims="false true"
pair_label=""
pair_holder=""
# keep_more names further lines of the probe to keep, each behind a bar.
keep_more=""

followconsumer() {
	local kind spawn arm reclaim guard
	for kind in $follow_kinds; do
		case $kind in
		two) spawn="gogc=100;gogc=100" ;;
		three) spawn="gogc=100;gogc=100;gogc=100" ;;
		late) spawn="gogc=100;gogc=100;start-after=2s" ;;
		esac
		for arm in $follow_arms; do
			guard=query
			[ "$arm" = reserve ] && guard=enforce
			for reclaim in $pair_reclaims; do
				# shellcheck disable=SC2046 # the flags of the arm are words
				many "follow consumer procs=$kind arm=$arm reclaim=$reclaim$pair_label" 256M -workload burst -guard "$guard" -gomemlimit 0.9 \
					-workers "$pair_workers" -size "$pair_size" -hold 100ms -duration "$pair_duration" -follow-cores 2 \
					-reclaim-on-reject="$reclaim" -trace="$pair_trace" \
					$(follow_flags "$arm") -spawn "$spawn$pair_holder"
			done
		done
	done
}

# followreserve: the cells of followconsumer at the fixed limit with TryReserve, the control for asking alone.
followreserve() {
	follow_arms=reserve
	followconsumer
	follow_arms="fixed wide follow"
}

# reclaimpair: the two processes of followconsumer at the fixed limit, asking alone and reserving,
# each with and without a call to Reclaim after a refusal.
reclaimpair() {
	follow_arms="fixed reserve"
	follow_kinds=two
	followconsumer
	follow_arms="fixed wide follow"
	follow_kinds="two three late"
}

# reclaimtrace: reclaimpair with a line at each admission and each return of Reclaim.
reclaimtrace() {
	pair_trace=true
	reclaimpair
	pair_trace=false
}

# pairsizes: the traced pair with fewer callers in a process and with smaller requests.
# The margin is 51 MiB; what the other process can have in flight is 64, 32, 32 and 8 MiB, against 128 MiB in reclaimpair.
pairsizes() {
	local spec
	follow_arms="fixed reserve"
	follow_kinds=two
	pair_trace=true
	for spec in 2:33554432 1:33554432 4:8388608 4:2097152; do
		pair_workers=${spec%%:*}
		pair_size=${spec##*:}
		pair_label=" workers=$pair_workers size=$pair_size"
		followconsumer
	done
	follow_arms="fixed wide follow"
	follow_kinds="two three late"
	pair_trace=false
	pair_workers=4
	pair_size=33554432
	pair_label=""
}

# pairlong: the traced pair without Reclaim for 180 s, past three calls of the net and the runtime's forced collection.
pairlong() {
	local saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	follow_arms="fixed reserve"
	follow_kinds=two
	pair_trace=true
	pair_reclaims=false
	pair_duration=180s
	pair_label=" duration=180s"
	followconsumer
	follow_arms="fixed wide follow"
	follow_kinds="two three late"
	pair_trace=false
	pair_reclaims="false true"
	pair_duration=5s
	pair_label=""
	runs=$saved
}

# pair_defaults puts back what the cells of the pair changed.
pair_defaults() {
	follow_arms="fixed wide follow"
	follow_kinds="two three late"
	pair_workers=4
	pair_size=33554432
	pair_duration=5s
	pair_trace=false
	pair_reclaims="false true"
	pair_label=""
	pair_holder=""
}

# held is a third process that keeps 96 MiB live, allocates next to nothing and asks the guard nothing.
# With it the pair of 4 callers of 8 MiB, which alone never came near the margin, is refused.
held=";workload=steady live=100663296 workers=1 size=65536 rate=0.1 guard=none gogc=5"

# pairheld: the traced pair beside the process of held.
# What the other process can have in flight is 32, 64 and 128 MiB against a margin of 51 MiB;
# the last is the control that must be killed for the cell to test anything.
pairheld() {
	local spec
	follow_arms="fixed reserve"
	follow_kinds=two
	pair_trace=true
	pair_holder=$held
	for spec in 4:8388608 2:33554432 4:33554432; do
		pair_workers=${spec%%:*}
		pair_size=${spec##*:}
		pair_label=" held=96M workers=$pair_workers size=$pair_size"
		followconsumer
	done
	pair_defaults
}

# pairheldlong: for 180 s, the two cells in which the reserving pair was refused and not killed in 5 s.
pairheldlong() {
	local saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	follow_arms=reserve
	follow_kinds=two
	pair_trace=true
	pair_duration=180s
	pair_workers=4
	pair_size=8388608
	pair_holder=$held
	pair_label=" held=96M workers=4 size=8388608 duration=180s"
	followconsumer
	pair_holder=""
	pair_reclaims=false
	pair_workers=2
	pair_size=33554432
	pair_label=" workers=2 size=33554432 duration=180s"
	followconsumer
	pair_defaults
	runs=$saved
}

# pairpause: pairlong with the progress lines kept: what a process had collected, and its guard had called, when a pause ended.
pairpause() {
	keep_more="|PROGRESS"
	pairlong
	keep_more=""
}

# reclaimone: one process with the callers of the pair, 8 of them, that calls Reclaim after a refusal:
# whether the kills of the pair need a second process.
reclaimone() {
	local guard
	for guard in query enforce; do
		many "reclaim one workers=8 guard=$guard reclaim=true" 256M -workload burst -guard "$guard" -gomemlimit 0.9 \
			-workers 8 -size 33554432 -hold 100ms -duration 5s -reclaim-on-reject=true -trace=true
	done
}

followshed() {
	local arm saved=$runs
	[ "$runs" -gt 3 ] && runs=3
	for arm in fixed follow; do
		# shellcheck disable=SC2046 # the flags of the arm are words
		many "follow shedding arm=$arm" quota:1G:100% -workload queue -guard query -gomemlimit 0.9 \
			-size 65536 -shed-step 0.1 -duration 90s -use-level=true -follow-cores 1 $(follow_flags "$arm") \
			-spawn "rate=40;rate=10;rate=5" -cpu-window 10s
	done
	runs=$saved
}

# herd_run LABEL QUOTA N INTERVAL LIVE WORKERS SIZE GUARD RATE [waits]: one run of N processes that each keep LIVE bytes as a list of nodes
# and whose WORKERS callers each reserve a buffer of up to SIZE, write it, hold it one interval and drop it;
# RATE is the most MiB a second a process asks for, 0 for no bound; with waits a process ahead of RATE waits 10 ms at a time,
# as a refused caller does, where otherwise it sleeps once.
herd_run() {
	local label=$1 quota=$2 n=$3 interval=$4 live=$5 workers=$6 size=$7 guard=$8 rate=$9 waits=${10:-} spawn i
	spawn=gogc=100
	for i in $(seq 2 "$n"); do spawn="$spawn;gogc=100"; done
	one "herd $label guard=$guard$waits" "$quota" -workload burst -guard "$guard" ${waits:+-pace-waits} -gomemlimit "$herd_gomemlimit" -interval "$interval" \
		-live "$live" -live-pointers -workers "$workers" -size "$size" -hold "$interval" -rate "$rate" \
		-duration "$herd_duration" -trace="$herd_trace" -spawn "$spawn" -cpu-window 10s
}

# own_gap CEILING: the runs that follow get CEILING as the most the gap between the guard's calls grows to,
# which the probe sets by WithMaxFreeGap; 0 or 30s leaves the default of 30 s.
own_gap() {
	if [ "$1" = 0 ] || [ "$1" = 30s ]; then
		unset OOM_PROBE_MAX_FREE_GAP
	else
		export OOM_PROBE_MAX_FREE_GAP=$1
	fi
}

# admitted_rate OUTPUT: the mean over the processes of a run of what each wrote, in MiB a second,
# from their SUMMARY lines; 0 where there is none.
admitted_rate() {
	awk '/^ *P[0-9]+ SUMMARY / { for (i = 1; i <= NF; i++) if ($i ~ /^mib_per_s=/) { s += substr($i, 11); n++ } }
		END { if (n) printf "%.2f", s / n; else print 0 }' <<<"$1"
}

# rotate I WORDS...: the words, begun I - 1 places further on, so that the order of the builds changes from run to run.
rotate() {
	local i=$1
	shift
	[ $# -gt 0 ] || return 0
	i=$(((i - 1) % $#))
	echo "${@:i+1}" "${@:1:i}"
}

# gap_pair LABEL CEILING CPU N INTERVAL LIVE WORKERS SIZE: one run of herd under CEILING,
# then the same processes without a guard in 2 GiB, paced to what the processes of that run wrote,
# and those once more with the waits of a refused caller.
gap_pair() {
	local label=$1 c=$2 cpu=$3 out rate
	shift 3
	own_gap "$c"
	out=$(herd_run "$label" "quota:1G:$cpu" "$@" enforce 0)
	own_gap 0
	echo "$out"
	rate=$(admitted_rate "$out")
	[ "$rate" != 0 ] || return 0
	herd_run "$label" "quota:2G:$cpu" "$@" none "$rate"
	herd_run "$label" "quota:2G:$cpu" "$@" none "$rate" waits
}

# The ceilings of herdgap with 3 processes and with 10, and of gapwaiters; 30s is the default, and an empty list leaves the size out.
gap3="30s"
gap10="30s"
gapw="30s 5s"

herdgap() {
	local i c saved=$herd_duration
	herd_duration=300s
	keep_more="|PROGRESS"
	for i in $(seq "$herd_first" "$runs"); do
		# shellcheck disable=SC2086 # a list of ceilings
		for c in $(rotate "$i" $gap3); do
			gap_pair "n=3 gap=$c i=$i" "$c" 100% 3 100ms 167772160 2 33554432
		done
		# shellcheck disable=SC2086 # a list of ceilings
		for c in $(rotate "$i" $gap10); do
			gap_pair "n=10 gap=$c i=$i" "$c" 30% 10 500ms 50331648 1 14680064
		done
	done
	keep_more=""
	herd_duration=$saved
}

herdidle() {
	local i saved=$herd_duration saved_runs=$runs
	herd_duration=300s
	[ "$runs" -gt 3 ] && runs=3
	keep_more="|PROGRESS"
	for i in $(seq "$runs"); do
		herd_run "n=3 gap=idle i=$i" quota:2G:100% 3 100ms 167772160 2 33554432 idle 0
		herd_run "n=10 gap=idle i=$i" quota:2G:30% 10 500ms 50331648 1 14680064 idle 0
	done
	keep_more=""
	herd_duration=$saved
	runs=$saved_runs
}

# gapwaiters: the process keeps 160 MiB in 512 MiB and asks for 150 MiB at a time; two such buffers do not fit in its budget,
# so every call after the first waits until a call of the guard has collected the buffer before.
# From 120 s on it asks nothing for 200 s, then asks again for 60 s. That is more than three times the longest ceiling:
# a call that waits when the quiet time begins may wait one ceiling, the buffer it then drops is collected one ceiling later,
# and the gap returns one ceiling after that.
gapwaiters() {
	local i c saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	keep_more="|WAIT"
	for i in $(seq "$runs"); do
		# shellcheck disable=SC2086 # a list of ceilings
		for c in $(rotate "$i" $gapw); do
			own_gap "$c"
			one "gapwaiters gap=$c i=$i" quota:512M:100% -workload waiters -guard enforce -gomemlimit 0.9 -interval 100ms \
				-live 167772160 -size 157286400 -duration 380s -quiet-at 120s -quiet-for 200s
			own_gap 0
		done
	done
	keep_more=""
	runs=$saved
}

# gap_one LABEL CEILING DURATION ARGS...: one process in 512 MiB that keeps 160 MiB as a list
# and whose 2 callers reserve buffers of up to 32 MiB, hold each one interval and ask again 10 ms after a refusal,
# quiet from 100 s on; a line at each call of the guard.
gap_one() {
	local label=$1 c=$2 duration=$3
	shift 3
	own_gap "$c"
	one "$label gap=$c" quota:512M:100% -workload burst -guard enforce -gomemlimit 0.9 -interval 100ms \
		-live 167772160 -live-pointers -workers 2 -size 33554432 -hold 100ms -duration "$duration" -quiet-at 100s -calls "$@"
	own_gap 0
}

# gapbursts: quiet for 15 s, less than the ceiling, and for 90 s, more than twice the ceiling, then 60 s at the margin again.
gapbursts() {
	local i c saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	keep_more="|CALL"
	for i in $(seq "$runs"); do
		for c in $(rotate "$i" 30s); do
			gap_one "gapbursts quiet=15s i=$i" "$c" 175s -quiet-for 15s
			gap_one "gapbursts quiet=90s i=$i" "$c" 250s -quiet-for 90s
		done
	done
	keep_more=""
	runs=$saved
}

# gapdrop: at 100 s the process drops its 160 MiB and asks for 300 MiB, which fits only once they are collected, for 90 s at most.
gapdrop() {
	local i c wait saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	keep_more="|CALL|QDROP"
	for i in $(seq "$runs"); do
		for c in $(rotate "$i" 30s); do
			for wait in try reserve; do
				gap_one "gapdrop wait=$wait i=$i" "$c" 200s -quiet-for 90s -quiet-drop -request 314572800 -wait "$wait"
			done
		done
	done
	keep_more=""
	runs=$saved
}
herd_duration=180s
herd_trace=false
herd_gomemlimit=0.9
# The first run of herd, so that a long cell can be made in parts: the runs go from it to the number of runs.
herd_first=1
# What a process of the guarded cell was admitted, in MiB a second, which paces its control; set from a run made before.
rate3=0
rate10=0

# herd: a share is 80% of the limit over the processes, 273 MiB of 3 and 82 MiB of 10. The margin is 205 MiB. With 3 processes the two others can admit 2 callers of 32 MiB each in an interval, 128 MiB;
# with 10, the nine others one caller of 14 MiB each, 126 MiB.
herd() {
	local i
	keep_more="|PROGRESS"
	for i in $(seq "$herd_first" "$runs"); do
		herd_run "n=3 within i=$i" quota:1G:100% 3 100ms 167772160 2 33554432 enforce 0
		if [ "$i" -le 5 ] && [ "$rate3" != 0 ]; then
			herd_run "n=3 within i=$i" quota:2G:100% 3 100ms 167772160 2 33554432 none "$rate3"
			herd_gomemlimit=0.267
			herd_run "n=3 share i=$i" quota:1G:100% 3 100ms 167772160 2 33554432 none "$rate3"
			herd_gomemlimit=0.9
		fi
		herd_run "n=10 within i=$i" quota:1G:30% 10 500ms 50331648 1 14680064 enforce 0
		if [ "$i" -le 5 ] && [ "$rate10" != 0 ]; then
			herd_run "n=10 within i=$i" quota:2G:30% 10 500ms 50331648 1 14680064 none "$rate10"
			herd_gomemlimit=0.08
			herd_run "n=10 share i=$i" quota:1G:30% 10 500ms 50331648 1 14680064 none "$rate10"
			herd_gomemlimit=0.9
		fi
	done
	keep_more=""
}

# herdabove: 8 callers of 32 MiB in each of 3 processes, 512 MiB over the two others,
# and 2 callers of 28 MiB in each of 10, 504 MiB over the nine others. The control that must be killed.
herdabove() {
	local i saved=$runs
	[ "$runs" -gt 5 ] && runs=5
	keep_more="|PROGRESS"
	for i in $(seq "$runs"); do
		herd_run "n=3 above i=$i" quota:1G:100% 3 100ms 167772160 8 33554432 enforce 0
		herd_run "n=10 above i=$i" quota:1G:30% 10 500ms 50331648 2 29360128 enforce 0
	done
	keep_more=""
	runs=$saved
}

# herdpaced: the 10 processes of herd asking at a quarter of rate10, and the same without a guard in 2 GiB.
herdpaced() {
	local i saved=$runs quarter
	[ "$runs" -gt 3 ] && runs=3
	quarter=$(awk -v r="$rate10" 'BEGIN { printf "%.2f", r / 4 }')
	keep_more="|PROGRESS"
	for i in $(seq "$runs"); do
		herd_run "n=10 paced i=$i" quota:1G:30% 10 500ms 50331648 1 14680064 enforce "$quarter"
		herd_run "n=10 paced i=$i" quota:2G:30% 10 500ms 50331648 1 14680064 none "$quarter"
	done
	keep_more=""
	runs=$saved
}

# level_run LABEL QUOTA INTERVAL DURATION SPAWN: the processes of SPAWN in 1 GiB, each the fill workload with a guard that refuses nothing,
# and the level of each printed sample by sample.
level_run() {
	keep_more="|LEVEL|LEVELSEC|LEVELS|FILL_READY|FILL_DONE"
	# shellcheck disable=SC2086 # no words when level_low is empty
	one "$1" "$2" -workload fill -guard shadow -gomemlimit 0.9 -interval "$3" -size 1048576 -workers 1 -duration "$4" \
		${level_low:+-low $level_low} -spawn "$5"
	keep_more=""
}

# The threshold of the level low in level_run, as a share of the total; empty leaves the default.
level_low=""

# draw MS: a whole number of milliseconds from 0 up to MS, drawn anew at each call.
draw() {
	echo $((RANDOM % $1))
}

# times N ENTRY: ENTRY N times, as -spawn wants them.
times() {
	local i out=$2
	for i in $(seq 2 "$1"); do out="$out;$2"; done
	echo "$out"
}

# cliff: a process that keeps 128 MiB and holds a free heap of 600 MiB, which is more than its budget,
# beside processes that ask nothing and fill the container slowly until their budget is 32 MiB under 0;
# with the guard's own calls to return memory, and without them.
cliff() {
	local i free saved=$runs holder
	[ "$runs" -gt 5 ] && runs=5
	for i in $(seq "$runs"); do
		for free in true false; do
			holder="live=134217728 shed=629145600 guard-free=$free"
			level_run "cliff n=3 guard_free=$free i=$i" quota:1G:100% 100ms 30s \
				"$holder;$(times 2 "fill=419430400 fill-at=4s fill-past=33554432 rate=20")"
			level_run "cliff n=10 guard_free=$free i=$i" quota:1G:30% 500ms 50s \
				"$holder;$(times 9 "fill=419430400 fill-at=8s fill-past=33554432 rate=2.5")"
		done
	done
	runs=$saved
}

# The bytes one process writes in the cell speed, which speedcal measures: fill3=N fill10=N on the command line set them.
fill3=0
fill10=0

# speed_run LABEL N RATE FILL PAST DURATION: N processes that keep 250 MiB in one and 200 MiB in the others together;
# the one then writes FILL bytes at RATE MiB a second, 0 for as fast as it can, or stops PAST bytes under a budget of 0.
speed_run() {
	local label=$1 n=$2 rate=$3 fill=$4 past=$5 duration=$6 quota=quota:1G:100% interval=100ms at=3s others=104857600
	if [ "$n" = 10 ]; then
		quota=quota:1G:30% interval=500ms at=5s others=23068672
	fi
	level_run "$label" "$quota" "$interval" "$duration" \
		"live=262144000 fill=$fill fill-at=$at fill-past=$past rate=$rate size=4194304 workers=4;$(times $((n - 1)) "live=$others")"
}

# speedcal: how much the one process writes, slowly, to take the budget 24 MiB under 0; its FILL_DONE line says.
speedcal() {
	speed_run "speedcal n=3" 3 50 629145600 25165824 20s
	speed_run "speedcal n=10" 10 20 629145600 25165824 40s
}

# speed: the growth of one process against the band of the level low, a tenth of the total, 102 MiB:
# half a band in an interval of the guard, a whole band, two, and as fast as the process can write.
speed() {
	local i rate
	if [ "$fill3" = 0 ] || [ "$fill10" = 0 ]; then
		echo "speed needs fill3= and fill10=, from speedcal" >&2
		exit 2
	fi
	for i in $(seq "$runs"); do
		for rate in 512 1024 2048 0; do
			speed_run "speed n=3 rate=$rate i=$i" 3 "$rate" "$fill3" -1 10s
		done
		for rate in 102 205 410 0; do
			speed_run "speed n=10 rate=$rate i=$i" 10 "$rate" "$fill10" -1 15s
		done
	done
}

# drawn_run LABEL N RATE LOW: the processes of speed_run, each started after a wait drawn from 0 to one interval,
# so that each guard samples at its own place in the interval, and the writing started a time drawn the same way later.
# LOW is the threshold of the level low, or empty for the default. The draws are in the label, the writer's two first.
drawn_run() {
	local label=$1 n=$2 rate=$3 quota=quota:1G:100% interval=100ms ms=100 at=3000 others=104857600 fill=$fill3 duration=10s
	local i d w entries
	if [ "$n" = 10 ]; then
		quota=quota:1G:30% interval=500ms ms=500 at=5000 others=23068672 fill=$fill10 duration=15s
	fi
	d="$(draw "$ms"),$(draw "$ms")"
	entries="live=262144000 fill=$fill fill-at=$((at + ${d#*,}))ms fill-past=-1 rate=$rate size=4194304 workers=4 start-after=${d%,*}ms"
	for i in $(seq 2 "$n"); do
		w=$(draw "$ms")
		d="$d,$w"
		entries="$entries;live=$others start-after=${w}ms"
	done
	level_low=$4
	level_run "$label draws=$d" "$quota" "$interval" "$duration" "$entries"
	level_low=""
}

# speeddrawn: the growth of one process against the band of the level low, at any place in the interval:
# with the default band, a tenth of the total, at half a band in an interval, at one band and at two;
# and with a band of a fifth of the total at two default bands.
# The two rows in which the band is the growth in an interval run in a third of the runs.
speeddrawn() {
	local i third=$(((runs + 2) / 3))
	if [ "$fill3" = 0 ] || [ "$fill10" = 0 ]; then
		echo "speeddrawn needs fill3= and fill10=, from speedcal" >&2
		exit 2
	fi
	for i in $(seq "$runs"); do
		drawn_run "speeddrawn n=3 rate=512 low=0.1 i=$i" 3 512 ""
		drawn_run "speeddrawn n=3 rate=2048 low=0.2 i=$i" 3 2048 0.2
		drawn_run "speeddrawn n=10 rate=102 low=0.1 i=$i" 10 102 ""
		drawn_run "speeddrawn n=10 rate=410 low=0.2 i=$i" 10 410 0.2
		if [ "$i" -le "$third" ]; then
			drawn_run "speeddrawn n=3 rate=1024 low=0.1 i=$i" 3 1024 ""
			drawn_run "speeddrawn n=3 rate=2048 low=0.1 i=$i" 3 2048 ""
			drawn_run "speeddrawn n=10 rate=205 low=0.1 i=$i" 10 205 ""
			drawn_run "speeddrawn n=10 rate=410 low=0.1 i=$i" 10 410 ""
		fi
	done
}

# The free heaps of the holder in the cells cliffnear and cliffhold, in bytes, a little under its budget: near=A,B.
# The bytes each of the others writes in cliffhold: hold=N.
near=""
hold=0

# cliffnear: the holder of cliff with a free heap a little smaller than its budget, started after a wait drawn from 0 to one interval,
# beside processes that fill the container at half a band of the level low in an interval, all together;
# with the guard's own calls to return memory, and without them.
cliffnear() {
	local i free shed holder w
	if [ -z "$near" ]; then
		echo "cliffnear needs near=, the free heaps in bytes" >&2
		exit 2
	fi
	for i in $(seq "$runs"); do
		for shed in ${near//,/ }; do
			for free in true false; do
				w=$(draw 100)
				holder="live=134217728 shed=$shed guard-free=$free start-after=${w}ms"
				level_run "cliffnear n=3 shed=$shed guard_free=$free i=$i draws=$w" quota:1G:100% 100ms 30s \
					"$holder;$(times 2 "fill=419430400 fill-at=4s fill-past=33554432 rate=256 size=4194304 workers=2")"
				w=$(draw 500)
				holder="live=134217728 shed=$shed guard-free=$free start-after=${w}ms"
				level_run "cliffnear n=10 shed=$shed guard_free=$free i=$i draws=$w" quota:1G:30% 500ms 50s \
					"$holder;$(times 9 "fill=419430400 fill-at=8s fill-past=33554432 rate=11.4")"
			done
		done
	done
}

# cliffhold: the holder of cliffnear with the first free heap of near, beside two processes that each write hold bytes and keep them,
# so that the container stays for 90 s where the kernel leaves less room than the holder's budget counts;
# with the guard's own calls to return memory, and without them.
cliffhold() {
	local i free shed=${near%%,*}
	if [ -z "$near" ] || [ "$hold" = 0 ]; then
		echo "cliffhold needs near= and hold=" >&2
		exit 2
	fi
	for i in $(seq "$runs"); do
		for free in true false; do
			level_run "cliffhold n=3 shed=$shed guard_free=$free i=$i" quota:1G:100% 100ms 100s \
				"live=134217728 shed=$shed guard-free=$free;$(times 2 "fill=$hold fill-at=4s rate=20")"
		done
	done
}

# queuedrop: a queue of 192 MiB of nodes of 64 bytes beside 128 MiB of nodes that stay live, in 1 GiB:
# allocated alone, and with a node that stays live made after each of its nodes;
# the oldest tenth and the oldest half dropped, then Reclaim.
queuedrop() {
	local cpu mixed step
	for cpu in 100% 30%; do
		for mixed in false true; do
			for step in 0.1 0.5; do
				many "queuedrop cpu=$cpu mixed=$mixed step=$step" "quota:1G:$cpu" -workload shed -guard query -gomemlimit 0.9 \
					-live 134217728 -live-pointers -shed 201326592 -shed-kind oldest -shed-step "$step" -interleave="$mixed" -duration 120s
			done
		done
	done
}

# droplate: the cell drop in 1 GiB with TryReserve, the cache held 240 s first:
# past the second call of the net, which then waits 2 minutes or more for the next.
droplate() {
	many "droplate gogc=100 wait=try hold=240s" 1G -workload drop -live 671088640 -size 1048576 -request 536870912 \
		-duration 300s -guard enforce -margin 0.05 -gogc 100 -wait try -hold-cache 240s
}

# consumer: the configuration of the first consumer against the same with reservations,
# then both with the shares that the README advises for several processes.
consumer() {
	local guard
	for guard in query enforce; do
		many "consumer limit=256M gomemlimit=0.9 guard=$guard" twoproc \
			-workload burst -guard "$guard" -gomemlimit 0.9 -workers 4 -size 33554432 -hold 100ms -duration 5s
	done
	for guard in query enforce; do
		many "consumer limit=256M gomemlimit=0.4 margin=0.05 guard=$guard" twoproc \
			-workload burst -guard "$guard" -gomemlimit 0.4 -margin 0.05 -workers 4 -size 33554432 -hold 100ms -duration 5s
	done
}

pressure() {
	local i before code
	if [ "$v2" = 0 ]; then
		echo "cgroup v1: memory.pressure does not exist"
		return 0
	fi
	parent_slice 256M
	for i in $(seq "$runs"); do
		echo "PRESSURE_RUN i=$i"
		before=$(oom_kills)
		code=0
		docker run --rm --cgroup-parent "$slice" -v "$probe:/oom:ro" "$image" /oom -workload grow -size 1048576 -duration 60s 2>&1 |
			grep '^PRESSURE ' || code=$?
		echo "PRESSURE_END i=$i exit=$code oom_kills=$(($(oom_kills) - before))"
	done
	systemctl stop "$slice"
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
if [ "${1:-}" = -gate ]; then
	gate=1
	shift
fi
[ $# -gt 0 ] || {
	sed -n '7,60s/^# \?//p' "$0" >&2
	exit 2
}
describe
for p in "$@"; do
	case $p in
	sweepgl=* | sweepm=* | rate3=* | rate10=* | herd_trace=* | herd_duration=* | herd_first=* | fill3=* | fill10=* | gap3=* | gap10=* | gapw=* | near=* | hold=*)
		declare "$p"
		continue
		;;
	ceiling=*)
		own_gap "${p#*=}"
		continue
		;;
	herd | herdabove | herdpaced) ;;
	cliff | speedcal | speed | speeddrawn | cliffnear | cliffhold) ;;
	queuedrop | droplate) ;;
	herdgap | herdidle | gapwaiters | gapbursts | gapdrop) ;;
	burst | parent | pagecache | twoproc | change | sweep | steady | gomemlimit | unwritten | pressure | retain | fixcost | frag | fragcredit | gap | alllive | drop) ;;
	lead | reclaim | shedding | cost | costlong | costguards | reclaimgap | consumer) ;;
	followholder | followconsumer | followreserve | reclaimpair | reclaimtrace | reclaimone | pairsizes | pairlong | pairheld | pairheldlong | pairpause | followshed) ;;
	*) echo "unknown part $p" >&2; exit 2 ;;
	esac
	echo "== $p"
	"$p"
done
