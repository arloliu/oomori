#!/usr/bin/env bash
# Build samplecost and print, for each way of reading, the time of one sample and its system calls:
# as the probe counts them itself, and as strace counts them, which checks the probe's own count.
# Arguments are passed on to the probe, for example: -path /user.slice -levels 1
# The report of 2026-11-26 read three files of a level: -files memory.max,memory.current,memory.stat
# Needs go and strace, and a memory cgroup of either version.
# It mounts nothing and writes only under a temporary directory.
set -euo pipefail

cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
CGO_ENABLED=0 go build -o "$work/samplecost" .

echo "kernel $(uname -r), $(wc -l </proc/self/mountinfo) lines of mountinfo"
for mode in reopen reopen-check kept resolve; do
	# Every run describes the levels it found; the last line is the measurement.
	"$work/samplecost" -mode "$mode" -n 5000 "$@" | tail -n 1
	for n in 0 1000; do
		strace -f -c -o "$work/strace.$n" "$work/samplecost" -mode "$mode" -n "$n" "$@" >/dev/null
	done
	# Calls of the 1000 samples, less those of start-up, per sample.
	awk 'NR == FNR { base[$NF] = $4; next }
	     $NF ~ /^(openat|open|read|pread64|close)$/ { per = ($4 - base[$NF]) / 1000; total += per; printf "  %s=%g", $NF, per }
	     END { printf "  total=%g per sample by strace\n", total }' "$work/strace.0" "$work/strace.1000"
done
"$work/samplecost" -mode fresh "$@"
