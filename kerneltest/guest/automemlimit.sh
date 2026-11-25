#!/usr/bin/env bash
# Runs as the login user inside the guest, next to the three automemlimit probes, and uses sudo.
# Runs every probe in every scenario and prints one table row per scenario.
# The pods of pods.yaml and Docker must already be there.
set -euo pipefail

image=docker.io/library/busybox:1.36
dir=$(pwd)
versions=(v0.7.4 v0.7.5 v1.0.2)
slice=oomoritest.slice
kube=(sudo env KUBECONFIG=/etc/kubernetes/admin.conf kubectl)

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	limit=memory.max
	select='$1 == 0 { print $3 }'
	other_namespace=host
else
	base=/sys/fs/cgroup/memory
	limit=memory.limit_in_bytes
	select='$2 ~ /(^|,)memory(,|$)/ { print $3 }'
	other_namespace=private
fi

printf '[Slice]\nMemoryMax=134217728\n' | sudo tee "/etc/systemd/system/$slice" >/dev/null
sudo systemctl daemon-reload
sudo systemctl restart "$slice"

# A process that covers the cgroup mount with a bind mount of its own level, then runs the probe.
cover="p=\$(awk -F: '$select' /proc/self/cgroup) && mount --bind \"$base\$p\" \"$base\" && exec \"\$0\""

# Reduces the probe's line to the limit, or to the error when there is one.
cell() {
	local out
	out=$("$@" 2>&1 | tail -1) || true
	case $out in
	*'err=<nil>') out=${out#limit=} && echo "${out% err=*}" ;;
	*err=*) echo "error: ${out#*err=}" ;;
	*) echo "failed: $out" ;;
	esac
}

row() {
	echo "| $1 | $2 | $3 | $4 | $5 |"
}

# on_host SCENARIO EXPECTED [systemd-run arguments...] [-- command prefix...]
on_host() {
	local scenario=$1 expected=$2 props=() cells=()
	shift 2
	while [ $# -gt 0 ] && [ "$1" != -- ]; do
		props+=("$1")
		shift
	done
	[ $# -gt 0 ] && shift
	for v in "${versions[@]}"; do
		cells+=("$(cell sudo systemd-run --quiet --wait --pipe --collect "${props[@]}" "$@" "$dir/aml-$v")")
	done
	row "$scenario" "$expected" "${cells[@]}"
}

# in_docker SCENARIO EXPECTED [docker run arguments...]
in_docker() {
	local scenario=$1 expected=$2 cells=()
	shift 2
	for v in "${versions[@]}"; do
		cells+=("$(cell sudo docker run --rm -v "$dir:/aml:ro" "$@" "$image" "/aml/aml-$v")")
	done
	row "$scenario" "$expected" "${cells[@]}"
}

# in_pod SCENARIO EXPECTED POD CONTAINER
in_pod() {
	local scenario=$1 expected=$2 pod=$3 container=$4 cells=()
	for v in "${versions[@]}"; do
		"${kube[@]}" cp "$dir/aml-$v" "$pod:/tmp/aml-$v" -c "$container" >/dev/null 2>&1 || true
		cells+=("$(cell "${kube[@]}" exec "$pod" -c "$container" -- "/tmp/aml-$v")")
	done
	row "$scenario" "$expected" "${cells[@]}"
}

uname -r
stat -fc 'cgroup file system: %T' /sys/fs/cgroup
grep MemTotal /proc/meminfo
sudo docker info --format 'docker {{.ServerVersion}}, cgroup driver {{.CgroupDriver}}'
kubepods=$(cat "$base/kubepods.slice/$limit")
echo "kubepods.slice $limit=$kubepods"
echo

row Scenario "Tightest cgroup limit" "${versions[@]}"
row --- --- --- --- ---
on_host "host service, limit 300M" 314572800 -p MemoryMax=300M
on_host "host service, no limit, slice limited to 128M" 134217728 --slice="$slice"
on_host "host service, limit 1G, slice limited to 128M" 134217728 --slice="$slice" -p MemoryMax=1G
on_host "host service, no limit anywhere" none
on_host "host service, limit 64G, above the memory of the machine" 68719476736 -p MemoryMax=64G
on_host "host service, limit 300M, cgroup mount covered by its own level" 314572800 -p MemoryMax=300M \
	-- unshare -m sh -c "$cover"
in_docker "docker, limit 256m" 268435456 --memory 256m
in_docker "docker, no limit" none
in_docker "docker, no limit, parent limited to 128M" 134217728 --cgroup-parent "$slice"
in_docker "docker, limit 1g, parent limited to 128M" 134217728 --cgroup-parent "$slice" --memory 1g
in_docker "docker, limit 256m, cgroup namespace: $other_namespace" 268435456 --memory 256m --cgroupns="$other_namespace"
in_pod "pod, container limited to 256Mi" 268435456 limited main
in_pod "pod, no limit, bounded by kubepods.slice" "$kubepods" besteffort main
in_pod "pod, container without a limit beside a limited one" "$kubepods" mixed unlimited
in_pod "pod, privileged container limited to 256Mi" 268435456 privileged main
