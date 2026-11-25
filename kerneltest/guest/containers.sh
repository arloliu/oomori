#!/usr/bin/env bash
# Runs as the login user inside the guest, next to dump.sh and walk.sh, and uses sudo where root is needed.
# Starts containers with Docker and Podman under each cgroup driver,
# and records what each one sees of its memory cgroup, from inside and from the node.
#
# Usage: containers.sh install|run
set -euo pipefail

image=docker.io/library/busybox:1.36
name=oomori-probe
parent_limit=134217728

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	limit=memory.max
else
	base=/sys/fs/cgroup/memory
	limit=memory.limit_in_bytes
fi

sec() {
	echo
	echo "## $*"
}

install() {
	export DEBIAN_FRONTEND=noninteractive
	sudo -E apt-get update -q
	sudo -E apt-get install -y -q docker.io
	# Rootless Podman needs the user's own D-Bus session, which a later login picks up.
	sudo -E apt-get install -y -q podman crun uidmap slirp4netns dbus-user-session ||
		echo "podman is not in the archive of this release"
}

# one LABEL ENGINE... -- RUN ARGUMENTS...
one() {
	local label=$1 engine=()
	shift
	while [ "$1" != -- ]; do
		engine+=("$1")
		shift
	done
	shift

	sec "$label: seen from inside"
	echo "run arguments: ${*:-(none)}"
	"${engine[@]}" rm -f "$name" >/dev/null 2>&1 || true
	if ! "${engine[@]}" run -d --name "$name" "$@" "$image" sleep infinity >/dev/null 2>run.err; then
		echo "SUMMARY failed label=$label: $(tr '\n' ' ' <run.err)"
		return 0
	fi
	[ -s run.err ] && echo "warning from the engine: $(tr '\n' ' ' <run.err)"
	echo "SUMMARY case label=$label"
	"${engine[@]}" exec -i "$name" sh -s <dump.sh

	sec "$label: seen from the node"
	sudo bash walk.sh "$("${engine[@]}" inspect -f '{{.State.Pid}}' "$name")"
	"${engine[@]}" rm -f "$name" >/dev/null
}

# cases LABEL PARENT ENGINE...
cases() {
	local label=$1 parent=$2
	shift 2
	one "$label; limit 256m" "$@" -- --memory 256m
	one "$label; no limit" "$@" --
	one "$label; limit 256m, cgroup namespace of the host" "$@" -- --memory 256m --cgroupns=host
	one "$label; limit 256m, private cgroup namespace" "$@" -- --memory 256m --cgroupns=private
	one "$label; limit 256m, privileged" "$@" -- --memory 256m --privileged
	if [ -n "$parent" ]; then
		one "$label; no limit, parent limited to 128m" "$@" -- --cgroup-parent "$parent"
	fi
}

# A parent cgroup with a limit of its own, made the way each driver expects it.
# Prints the name to pass to --cgroup-parent, or nothing when the limit did not take.
parent_for() {
	local dir
	case $1 in
	systemd)
		printf '[Slice]\nMemoryMax=%s\n' "$parent_limit" | sudo tee /etc/systemd/system/oomoritest.slice >/dev/null
		sudo systemctl daemon-reload
		sudo systemctl restart oomoritest.slice
		dir=$base/oomoritest.slice
		;;
	cgroupfs)
		dir=$base/oomoritest
		sudo mkdir -p "$dir"
		echo "$parent_limit" | sudo tee "$dir/$limit" >/dev/null
		;;
	esac
	if [ "$(cat "$dir/$limit" 2>/dev/null)" = "$parent_limit" ]; then
		[ "$1" = systemd ] && echo oomoritest.slice || echo /oomoritest
	else
		echo "the parent for the $1 driver does not show the limit: $(cat "$dir/$limit" 2>&1)" >&2
	fi
}

run() {
	sec environment
	uname -r
	stat -fc 'cgroup file system: %T' /sys/fs/cgroup
	grep MemTotal /proc/meminfo
	runc --version | head -1

	for driver in cgroupfs systemd; do
		echo "{\"exec-opts\": [\"native.cgroupdriver=$driver\"]}" | sudo tee /etc/docker/daemon.json >/dev/null
		sudo systemctl restart docker
		sudo docker pull -q "$image" >/dev/null
		sec "docker, $driver driver asked for: what the engine reports"
		sudo docker info --format 'version={{.ServerVersion}} driver={{.CgroupDriver}} cgroup=v{{.CgroupVersion}} runtime={{.DefaultRuntime}}'
		cases "docker, $driver driver" "$(parent_for "$driver")" sudo docker
	done

	if ! command -v podman >/dev/null; then
		sec "podman: not installed"
		return
	fi
	for manager in cgroupfs systemd; do
		sudo podman pull -q "$image" >/dev/null
		sec "podman as root, $manager manager asked for: what the engine reports"
		sudo podman --cgroup-manager="$manager" info \
			--format 'version={{.Version.Version}} manager={{.Host.CgroupManager}} cgroup={{.Host.CgroupsVersion}} runtime={{.Host.OCIRuntime.Name}}'
		cases "podman as root, $manager manager" "$(parent_for "$manager")" sudo podman --cgroup-manager="$manager"
	done

	podman pull -q "$image" >/dev/null
	sec "podman rootless: what the engine reports"
	podman info \
		--format 'version={{.Version.Version}} manager={{.Host.CgroupManager}} cgroup={{.Host.CgroupsVersion}} runtime={{.Host.OCIRuntime.Name}}'
	echo "controllers delegated to the user: $(cat "/sys/fs/cgroup/user.slice/user-$(id -u).slice/user@$(id -u).service/cgroup.controllers" 2>&1)"
	cases "podman rootless" "" podman
}

case ${1:-} in
install | run) "$1" ;;
*)
	echo "usage: containers.sh install|run" >&2
	exit 2
	;;
esac
