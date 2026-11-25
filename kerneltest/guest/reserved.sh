#!/usr/bin/env bash
# Runs as root inside the guest, after node-dump.sh has started the pods.
# Makes the kubelet reserve 512 MiB for the system,
# which lowers the limit of kubepods.slice below the memory of the machine,
# and records whether a container without a limit of its own can tell,
# from its cgroup files or from the limit the kubelet hands it in an environment variable.
set -euo pipefail

export KUBECONFIG=/etc/kubernetes/admin.conf

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	limit=memory.max
else
	base=/sys/fs/cgroup/memory
	limit=memory.limit_in_bytes
fi

before=$(cat "$base/kubepods.slice/$limit")
if ! grep -q '^systemReserved:' /var/lib/kubelet/config.yaml; then
	printf 'systemReserved:\n  memory: 512Mi\n' >>/var/lib/kubelet/config.yaml
	systemctl restart kubelet
	for _ in $(seq 60); do
		[ "$(cat "$base/kubepods.slice/$limit")" != "$before" ] && break
		sleep 1
	done
fi

grep MemTotal /proc/meminfo
echo "kubepods.slice $limit before=$before after=$(cat "$base/kubepods.slice/$limit")"
kubectl get nodes -o jsonpath='{range .items[*]}capacity={.status.capacity.memory} allocatable={.status.allocatable.memory}{"\n"}{end}'
echo "inside besteffort/main:"
# shellcheck disable=SC2016 # the variables belong to the shell in the container
kubectl exec besteffort -c main -- sh -c '
	d=/sys/fs/cgroup; [ -f $d/cgroup.controllers ] || d=$d/memory
	for f in memory.max memory.limit_in_bytes; do
		[ -f $d/$f ] && echo "$f=$(cat $d/$f)"
	done
	grep "^hierarchical_memory_limit" $d/memory.stat
	grep MemTotal /proc/meminfo
'

# The kubelet resolves the variable when it creates the container, so the pod is created again after the change.
kubectl delete pod downward --ignore-not-found --wait >&2
kubectl apply -f pods.yaml >&2
kubectl wait --for=condition=Ready pod/downward --timeout=120s >&2
echo "inside downward/main, a container without a limit: MEMORY_LIMIT=$(kubectl exec downward -c main -- printenv MEMORY_LIMIT)"
