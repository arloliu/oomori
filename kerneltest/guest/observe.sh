#!/usr/bin/env bash
# Runs as root inside the guest, next to the samplecost probe.
# Docker must already be there, and Podman on cgroup v2; vm.sh containers installs them.
# The pod needs the cluster.
#
# Usage: observe.sh start [DURATION]|status|collect|clean
#
# start    Starts the observer of the samplecost probe in each environment, for DURATION (1h by default):
#          on the node in a scope, in a Docker container, in a Podman pod on cgroup v2, and in a Kubernetes pod.
#          Each environment has a second container beside the observer, of the same project or pod.
#          A driver then runs in the background: the control mounts first, the operations every few minutes,
#          and the control mounts again before the end. Its log is drive.txt.
# status   Whether the driver is still running.
# collect  Prints the driver's log and what every observer printed,
#          leaving out the mountinfo baseline and the progress lines.
# clean    Removes the containers, the pods and the scope.
set -euo pipefail

image=docker.io/library/busybox:1.36
dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/samplecost
name=oomori-observe
interval=100ms
# The operations start after the first control and stop before the last one.
first_op=90
every=${OBSERVE_EVERY:-300}
kube=(env KUBECONFIG=/etc/kubernetes/admin.conf kubectl)
cri=(crictl --runtime-endpoint unix:///run/containerd/containerd.sock)

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	limit=memory.max
	scope_limit=MemoryMax
	envs=(node docker podman pod)
else
	limit=memory.limit_in_bytes
	scope_limit=MemoryLimit
	envs=(node docker pod)
fi

if [ "$(id -u)" != 0 ]; then
	echo "observe.sh has to run as root: it places mounts in other mount namespaces" >&2
	exit 1
fi
if [ ! -x "$probe" ]; then
	echo "no samplecost binary beside this script; vm.sh builds and pushes it" >&2
	exit 1
fi

log() {
	echo "$(date -u +%FT%T.%NZ) $*" >>"$dir/drive.txt"
}

seconds() {
	local d=$1
	case $d in
	*h) echo $((${d%h} * 3600)) ;;
	*m) echo $((${d%m} * 60)) ;;
	*s) echo "${d%s}" ;;
	*) echo "$d" ;;
	esac
}

start() {
	local duration=${1:-1h} observe args
	observe=(-mode observe -interval "$interval" -duration "$duration")
	args=$(printf '%s, ' "${observe[@]}")
	clean >/dev/null 2>&1 || true
	: >"$dir/drive.txt"

	# The node's observer has a mount namespace of its own, a slave of the node's:
	# the node's mounts still reach it, and the control mounts placed in it never reach systemd or the kubelet.
	setsid systemd-run --scope --quiet --unit "$name" -p "$scope_limit=1G" \
		unshare -m --propagation slave "$probe" "${observe[@]}" >"$dir/node.txt" 2>&1 </dev/null &

	local project=(--label "com.docker.compose.project=$name")
	docker run -d --name "$name" "${project[@]}" --memory 256m -v "$probe:/samplecost:ro" "$image" \
		/samplecost "${observe[@]}" >/dev/null
	docker run -d --name "$name-sibling" "${project[@]}" --memory 128m "$image" sleep infinity >/dev/null

	if [[ " ${envs[*]} " == *" podman "* ]]; then
		podman pod create --name "$name" >/dev/null
		podman run -d --pod "$name" --name "$name-main" --memory 256m -v "$probe:/samplecost:ro" "$image" \
			/samplecost "${observe[@]}" >/dev/null
		podman run -d --pod "$name" --name "$name-sibling" --memory 128m "$image" sleep infinity >/dev/null
	fi

	# OnFailure: the observer ends with 0 and stays ended; the sibling, stopped by the driver, comes back.
	"${kube[@]}" apply -f - >/dev/null <<-EOF
		apiVersion: v1
		kind: Pod
		metadata:
		  name: $name
		spec:
		  restartPolicy: OnFailure
		  terminationGracePeriodSeconds: 0
		  volumes:
		    - name: probe
		      hostPath: {path: $probe, type: File}
		  containers:
		    - name: main
		      image: busybox:1.36
		      command: [/samplecost, ${args%, }]
		      volumeMounts: [{name: probe, mountPath: /samplecost, readOnly: true}]
		      resources:
		        limits: {memory: 256Mi}
		    - name: sibling
		      image: busybox:1.36
		      command: [sleep, infinity]
		      resources:
		        limits: {memory: 128Mi}
	EOF
	"${kube[@]}" wait --for=condition=Ready "pod/$name" --timeout=120s >/dev/null

	setsid nohup bash "$dir/observe.sh" drive "$(seconds "$duration")" >>"$dir/drive.txt" 2>&1 </dev/null &
	echo "started for $duration in: ${envs[*]}"
}

# output ENV: what the observer of ENV printed so far.
output() {
	case $1 in
	node) cat "$dir/node.txt" ;;
	docker) docker logs "$name" 2>&1 ;;
	podman) podman logs "$name-main" 2>&1 ;;
	pod) "${kube[@]}" logs "$name" -c main ;;
	esac
}

# pid ENV: the process ID of the observer of ENV, as the node sees it.
pid() {
	local p
	case $1 in
	docker) docker inspect -f '{{.State.Pid}}' "$name" ;;
	podman) podman inspect -f '{{.State.Pid}}' "$name-main" ;;
	node) pgrep -f "^$probe -mode observe" ;;
	pod)
		for p in $(pgrep -f '^/samplecost -mode observe'); do
			grep -q kubepods "/proc/$p/cgroup" && echo "$p"
		done
		;;
	esac
}

# control SECONDS: in each environment, a file bound over the level's limit file and a tmpfs over the mount point,
# each for SECONDS, from the node and in the observer's own mount namespace.
control() {
	local held=$1 env p leaf point
	for env in "${envs[@]}"; do
		p=$(pid "$env")
		leaf=$(output "$env" | sed -n 's/^LEAF //p')
		point=$(output "$env" | sed -n 's/^POINT //p')
		log "control $env: $leaf/$limit covered for ${held}s"
		nsenter -t "$p" -m sh -c "mount --bind /etc/hostname $leaf/$limit && sleep $held; umount $leaf/$limit" ||
			log "control $env: the file mount failed"
		sleep 2
		log "control $env: $point covered for ${held}s"
		nsenter -t "$p" -m sh -c "mount -t tmpfs none $point && sleep $held; umount $point" ||
			log "control $env: the directory mount failed"
		sleep 2
	done
}

# operate N: one round of the operations: enter each container, change each limit, restart each sibling, reload systemd.
# The limit alternates between two values, so each round is a change.
operate() {
	local size=$((256 + $1 % 2 * 64))M p cg
	log "operations, round $1, limit $size"
	docker exec "$name" true
	"${kube[@]}" exec "$name" -c main -- true
	docker update --memory "$size" --memory-swap -1 "$name" >/dev/null
	systemctl set-property --runtime "$name.scope" "$scope_limit=$size"
	# The kubelet of these releases cannot change a running container's limit, so the node writes it, as the kubelet would.
	p=$(pid pod)
	if [ "$limit" = memory.max ]; then
		cg=/sys/fs/cgroup$(sed -n 's/^0:://p' "/proc/$p/cgroup")
	else
		cg=/sys/fs/cgroup/memory$(sed -n 's/^[0-9]*:memory://p' "/proc/$p/cgroup")
	fi
	echo $((${size%M} << 20)) >"$cg/$limit"
	docker restart -t 0 "$name-sibling" >/dev/null
	# The kubelet restarts the sibling it finds stopped.
	"${cri[@]}" stop "$("${cri[@]}" ps -q --name sibling --label "io.kubernetes.pod.name=$name")" >/dev/null
	if [[ " ${envs[*]} " == *" podman "* ]]; then
		podman exec "$name-main" true
		podman update --memory "$size" "$name-main" >/dev/null
		podman restart -t 0 "$name-sibling" >/dev/null
	fi
	systemctl daemon-reload
	log "operations, round $1 done"
}

drive() {
	local total=$1 begin round=0 now
	begin=$(date +%s)
	log "driver up, $total s"
	sleep 30
	control 0.5
	control 0.05
	now=$first_op
	while [ $((now + 90)) -lt "$total" ]; do
		sleep $((begin + now - $(date +%s)))
		round=$((round + 1))
		operate "$round" || log "operations, round $round failed"
		now=$((now + every))
	done
	sleep $((begin + total - 60 - $(date +%s)))
	control 0.5
	control 0.05
	log "driver done"
}

status() {
	if pgrep -f "observe[.]sh drive" >/dev/null; then
		echo running
	else
		echo finished
	fi
	tail -n 3 "$dir/drive.txt"
}

collect() {
	local env
	echo "## driver"
	cat "$dir/drive.txt"
	for env in "${envs[@]}"; do
		echo
		echo "## observer: $env"
		output "$env" | grep -Ev '^(BASE|PROGRESS) '
		echo "mountinfo baseline: $(output "$env" | grep -c '^BASE ') entries"
	done
	echo
	echo "## versions"
	uname -r
	docker version -f 'docker {{.Server.Version}}'
	command -v podman >/dev/null && podman version -f 'podman {{.Version}}'
	"${kube[@]}" version 2>/dev/null | grep -i server || true
}

clean() {
	docker rm -f "$name" "$name-sibling"
	if command -v podman >/dev/null; then
		podman pod rm -f "$name"
	fi
	"${kube[@]}" delete pod "$name" --grace-period=0 --ignore-not-found
	systemctl stop "$name.scope" 2>/dev/null || true
}

case ${1:-} in
start) start "${2:-}" ;;
drive) drive "$2" ;;
status | collect | clean) "$1" ;;
*)
	sed -n '6,16s/^# \?//p' "$0" >&2
	exit 2
	;;
esac
