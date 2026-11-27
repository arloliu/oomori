#!/usr/bin/env bash
# Runs as root inside the guest, next to pods.yaml and dump.sh.
# Starts the pods, records what each container sees, and records the same cgroups from the node,
# so that what a container cannot see is on record too.
set -euo pipefail

export KUBECONFIG=/etc/kubernetes/admin.conf
cri=(crictl --runtime-endpoint unix:///run/containerd/containerd.sock)

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	# shellcheck disable=SC2016 # an awk program
	select='$1 == 0 { print $3 }'
	files=(memory.max memory.high memory.current)
else
	base=/sys/fs/cgroup/memory
	# shellcheck disable=SC2016 # an awk program
	select='$2 ~ /(^|,)memory(,|$)/ { print $3 }'
	files=(memory.limit_in_bytes memory.usage_in_bytes memory.use_hierarchy)
fi

sec() {
	echo
	echo "## $*"
}

sec environment
uname -r
stat -fc 'cgroup file system: %T' /sys/fs/cgroup
kubelet --version
containerd --version
runc --version | head -1
grep cgroupDriver /var/lib/kubelet/config.yaml
grep SystemdCgroup /etc/containerd/config.toml
grep MemTotal /proc/meminfo
kubectl get nodes -o wide
kubectl get nodes -o jsonpath='{range .items[*]}capacity={.status.capacity.memory} allocatable={.status.allocatable.memory}{"\n"}{end}'

# A new cluster creates the default service account a little after the node is Ready.
for _ in $(seq 60); do
	kubectl get serviceaccount default >/dev/null 2>&1 && break
	sleep 1
done
kubectl apply -f pods.yaml >&2
kubectl wait --for=condition=Ready pod --all --timeout=300s >&2

for pod in limited two-limited mixed besteffort privileged; do
	kubectl get pod "$pod" \
		-o jsonpath='{range .status.containerStatuses[*]}{.name} {.containerID}{"\n"}{end}' |
		while read -r name id; do
			sec "pod $pod, container $name: seen from inside"
			kubectl exec -i "$pod" -c "$name" -- sh -s <dump.sh

			sec "pod $pod, container $name: seen from the node"
			pid=$("${cri[@]}" inspect -o go-template --template '{{.info.pid}}' "${id#containerd://}" </dev/null)
			kubectl get pod "$pod" -o jsonpath='qosClass={.status.qosClass}{"\n"}' </dev/null
			p=$(awk -F: "$select" "/proc/$pid/cgroup")
			while :; do
				d=$base${p%/}
				line=${p:-/}
				for f in "${files[@]}"; do
					# The root of the cgroup v2 hierarchy has none of these files; that is expected.
					# A file missing anywhere else, or one that exists and cannot be read, must stay visible.
					if [ -e "$d/$f" ]; then
						line+=" $f=$(cat "$d/$f" 2>/dev/null || echo UNREADABLE)"
					elif [ -z "${p%/}" ] && [ "$base" = /sys/fs/cgroup ]; then
						line+=" $f=absent"
					else
						line+=" $f=MISSING"
					fi
				done
				# cgroup v1 reports the tightest limit of the whole hierarchy in memory.stat.
				line+=" $(grep '^hierarchical_memory_limit' "$d/memory.stat" 2>/dev/null || true)"
				echo "$line"
				[ -z "${p%/}" ] && break
				p=${p%/*}
			done
		done
done
