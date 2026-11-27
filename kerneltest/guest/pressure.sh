#!/usr/bin/env bash
# Runs as the login user inside a cgroup v2 guest, and uses sudo where root is needed.
# Asks one question: does memory.pressure of a container rise
# when a limit on its parent, not a limit of its own, is what forces the kernel to reclaim?
# The same workload runs once under a parent limited to 128 MiB and once with no limit anywhere.
set -euo pipefail

image=docker.io/library/busybox:1.36
slice=oomoritest.slice
parent_limit=134217728

printf '[Slice]\nMemoryMax=%s\n' "$parent_limit" | sudo tee "/etc/systemd/system/$slice" >/dev/null
sudo systemctl daemon-reload
sudo systemctl restart "$slice"

# What the container runs: 90 MiB that cannot be reclaimed, then a file larger than the parent's limit.
# shellcheck disable=SC2016 # expanded by the shell in the container
workload='
show() {
	echo "--- $1"
	echo "memory.max=$(cat /sys/fs/cgroup/memory.max) memory.current=$(cat /sys/fs/cgroup/memory.current)"
	cat /sys/fs/cgroup/memory.pressure
	echo "memory.events: $(grep -E "^(max|oom|oom_kill) " /sys/fs/cgroup/memory.events | tr "\n" " ")"
}
show "at start"
dd if=/dev/zero of=/dev/shm/fill bs=1M count=90 2>/dev/null
show "after 90 MiB of shared memory"
dd if=/dev/zero of=/tmp/file bs=1M count=400 2>/dev/null
cat /tmp/file >/dev/null
show "after writing and reading a 400 MiB file"
'

events() {
	echo "$slice from the node: memory.max=$(cat "/sys/fs/cgroup/$slice/memory.max")" \
		"memory.events: $(grep -E '^(max|oom|oom_kill) ' "/sys/fs/cgroup/$slice/memory.events" | tr '\n' ' ')"
}

uname -r
grep MemTotal /proc/meminfo
sudo docker info --format 'docker {{.ServerVersion}}, cgroup driver {{.CgroupDriver}}'

echo
echo "## parent limited to 128 MiB, no limit on the container"
events
echo "$workload" | sudo docker run --rm -i --shm-size 256m --cgroup-parent "$slice" "$image" sh -s
events

echo
echo "## no limit on the container or on any parent"
echo "$workload" | sudo docker run --rm -i --shm-size 256m "$image" sh -s
