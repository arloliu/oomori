#!/usr/bin/env bash
# Boots an Ubuntu cloud image under QEMU with KVM, installs a single-node Kubernetes cluster in it,
# and records what a container can see of its memory cgroup: in a pod, and under Docker and Podman.
#
# Usage: vm.sh fetch|up|start|provision|probe|reserved|containers|pressure|automemlimit|mountid|samplecost|descriptors|resolve|guard [part...]|observe start [duration]|observe status|collect|clean|oom [-n runs] part...|ssh|down
#
# up makes a new guest from the published image; start boots the guest that up made, as it was left.
#
# Needs qemu-system-x86_64, qemu-img, genisoimage, ssh and access to /dev/kvm.
# Nothing here needs root on the host, and the host's kubeconfig is never touched:
# kubectl runs inside the guest.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)

# The guest: Ubuntu 24.04 with Kubernetes v1.31 is the cgroup v2 target environment.
release=${OOMORI_VM_RELEASE:-noble}
k8s_minor=${OOMORI_VM_K8S:-v1.31}

# Images, keys and raw output are large or host-specific, so they stay out of version control.
work=${OOMORI_VM_DIR:-$here/../../tmp/vm}/$release
port=${OOMORI_VM_SSH_PORT:-2222}

image_url=https://cloud-images.ubuntu.com/$release/current
image=$release-server-cloudimg-amd64.img

# The guest's host key is new on every boot, so it is neither checked nor remembered.
ssh_opts=(-i "$work/id_ed25519"
	-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null
	-o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)

guest() {
	ssh -p "$port" "${ssh_opts[@]}" ubuntu@127.0.0.1 "$@"
}

push() {
	scp -q -P "$port" "${ssh_opts[@]}" "$@" ubuntu@127.0.0.1:
}

fetch() {
	mkdir -p "$work"
	cd "$work"
	# The published image is replaced now and then, so the list is kept with the image it describes.
	if [ ! -f "$image" ]; then
		curl -fsSL --retry 3 -o SHA256SUMS "$image_url/SHA256SUMS"
		curl -fsSL --retry 3 -o "$image" "$image_url/$image"
	fi
	# shortcut: the checksum comes from the same server as the image, so it catches corruption only;
	# verify SHA256SUMS.gpg if the image ever feeds anything but a throwaway guest.
	grep " \*\?$image\$" SHA256SUMS | sha256sum -c -
}

up() {
	down
	cd "$work"
	[ -f id_ed25519 ] || ssh-keygen -q -t ed25519 -N '' -C oomori-vm -f id_ed25519
	# A fresh overlay every time: the guest starts from the published image.
	qemu-img create -q -f qcow2 -F qcow2 -b "$image" disk.qcow2 20G

	cat >user-data <<-EOF
		#cloud-config
		ssh_authorized_keys:
		  - $(cat id_ed25519.pub)
	EOF
	printf 'instance-id: oomori-%s\nlocal-hostname: oomori-%s\n' "$release" "$release" >meta-data
	genisoimage -quiet -output seed.iso -volid cidata -joliet -rock user-data meta-data

	qemu-system-x86_64 -accel kvm -cpu host -smp 2 -m 4096 \
		-drive file=disk.qcow2,if=virtio,format=qcow2 \
		-drive file=seed.iso,if=virtio,format=raw,readonly=on \
		-netdev "user,id=n0,hostfwd=tcp:127.0.0.1:$port-:22" -device virtio-net-pci,netdev=n0 \
		-display none -serial file:console.log -daemonize -pidfile qemu.pid

	for _ in $(seq 90); do
		if guest true 2>/dev/null; then
			guest uname -r
			return
		fi
		sleep 2
	done
	echo "guest did not answer on ssh; see $work/console.log" >&2
	return 1
}

start() {
	down
	cd "$work"
	if [ ! -f disk.qcow2 ]; then
		echo "no guest in $work; vm.sh up makes one" >&2
		return 1
	fi
	qemu-system-x86_64 -accel kvm -cpu host -smp 2 -m 4096 \
		-drive file=disk.qcow2,if=virtio,format=qcow2 \
		-drive file=seed.iso,if=virtio,format=raw,readonly=on \
		-netdev "user,id=n0,hostfwd=tcp:127.0.0.1:$port-:22" -device virtio-net-pci,netdev=n0 \
		-display none -serial file:console.log -daemonize -pidfile qemu.pid

	for _ in $(seq 90); do
		if guest true 2>/dev/null; then
			guest uname -r
			return
		fi
		sleep 2
	done
	echo "guest did not answer on ssh; see $work/console.log" >&2
	return 1
}

provision() {
	push "$here/install.sh"
	guest sudo bash install.sh "$k8s_minor"
}

probe() {
	mkdir -p "$work/out"
	push "$here/pods.yaml" "$here/dump.sh" "$here/node-dump.sh"
	guest sudo bash node-dump.sh >"$work/out/all.txt"
	echo "wrote $work/out/all.txt"
}

reserved() {
	push "$here/reserved.sh" "$here/pods.yaml"
	guest sudo bash reserved.sh | tee "$work/out/reserved.txt"
}

containers() {
	mkdir -p "$work/out"
	push "$here/containers.sh" "$here/dump.sh" "$here/walk.sh"
	guest bash containers.sh install
	# A new login, so that the user session the install step set up is in effect.
	guest bash containers.sh run >"$work/out/containers.txt"
	grep -c '^SUMMARY case' "$work/out/containers.txt"
}

pressure() {
	push "$here/pressure.sh"
	guest bash pressure.sh | tee "$work/out/pressure.txt"
}

automemlimit() {
	local probe=$here/../probe/automemlimit v
	mkdir -p "$work/bin" "$work/out"
	# One module file per release: the releases share a module path, so one module cannot require two of them.
	(
		cd "$probe"
		export CGO_ENABLED=0
		go build -o "$work/bin/aml-v1.0.2" .
		for v in v0.7.4 v0.7.5; do
			go build -modfile="$v.mod" -o "$work/bin/aml-$v" .
		done
	)
	# oomori's own two numbers stand beside them, from the probe that resolve builds.
	(cd "$here/../probe/resolve" && CGO_ENABLED=0 go build -o "$work/bin/resolve" .)
	push "$work"/bin/aml-v* "$work/bin/resolve" "$here/automemlimit.sh"
	guest bash automemlimit.sh | tee "$work/out/automemlimit.txt"
}

# samplecost_run NAME COMMAND...: runs one part of samplecost.sh in the guest and keeps what it prints under NAME.
# The probe is built here, without cgo so that it is one static file, because a container has no toolchain to build it.
# Errors are part of the record, and they are joined to the output in the guest so that each stays in its place.
samplecost_run() {
	local out=$work/out/$1.txt
	shift
	mkdir -p "$work/bin" "$work/out"
	(cd "$here/../probe/samplecost" && CGO_ENABLED=0 go build -o "$work/bin/samplecost" .)
	push "$work/bin/samplecost" "$here/samplecost.sh"
	guest "$@" '2>&1' | tee "$out"
}

mountid() {
	samplecost_run mountid bash samplecost.sh mountid
}

samplecost() {
	samplecost_run samplecost bash samplecost.sh cost
}

descriptors() {
	samplecost_run descriptors sudo bash samplecost.sh descriptors
}

# resolve: oomori's own resolver under real mounts; resolve.sh says what it sets up.
# The probe is built here as samplecost is, and what it prints is kept with the errors in their place.
resolve() {
	mkdir -p "$work/bin" "$work/out"
	(cd "$here/../probe/resolve" && CGO_ENABLED=0 go build -o "$work/bin/resolve" .)
	push "$work/bin/resolve" "$here/resolve.sh"
	guest sudo bash resolve.sh '2>&1' | tee "$work/out/resolve.txt"
}

# guard PART...: oomori's guard in a scope with a memory limit; guard.sh names the parts, all of them by default.
# The probe is built here as samplecost is, and what it prints is kept with the errors in their place.
guard() {
	mkdir -p "$work/bin" "$work/out"
	(cd "$here/../probe/guard" && CGO_ENABLED=0 go build -o "$work/bin/guard" .)
	push "$work/bin/guard" "$here/guard.sh"
	guest bash guard.sh "$@" '2>&1' | tee "$work/out/guard${1:+-$1}.txt"
}

# observe VERB...: the observer of the mounts in every environment of the guest; observe.sh says what each verb does.
# start returns at once and the observers run on in the guest; collect keeps what they printed.
observe() {
	mkdir -p "$work/bin" "$work/out"
	if [ "${1:-}" = start ]; then
		(cd "$here/../probe/samplecost" && CGO_ENABLED=0 go build -o "$work/bin/samplecost" .)
		push "$work/bin/samplecost" "$here/observe.sh"
	fi
	if [ "${1:-}" = collect ]; then
		guest sudo bash observe.sh collect '2>&1' | tee "$work/out/observe.txt"
	else
		guest sudo bash observe.sh "$@" '2>&1'
	fi
}

# oom [-n RUNS] PART...: the out-of-memory experiments of plan 004; oom.sh names the parts.
# The probe is built here as samplecost is, and what it prints is kept with the errors in their place.
oom() {
	mkdir -p "$work/bin" "$work/out"
	(cd "$here/../probe/oom" && CGO_ENABLED=0 go build -o "$work/bin/oom" .)
	push "$work/bin/oom" "$here/oom.sh"
	local IFS=-
	local name="$*"
	unset IFS
	guest sudo bash oom.sh "$@" '2>&1' | tee "$work/out/oom-${name:-all}.txt"
}

down() {
	[ -f "$work/qemu.pid" ] || return 0
	kill "$(cat "$work/qemu.pid")" 2>/dev/null || true
	rm -f "$work/qemu.pid"
}

case ${1:-} in
fetch | up | start | provision | probe | reserved | containers | pressure | automemlimit | mountid | samplecost | descriptors | resolve | down) "$1" ;;
guard) shift; guard "$@" ;;
observe) shift; observe "$@" ;;
oom) shift; oom "$@" ;;
ssh) shift; guest "$@" ;;
*)
	sed -n '2,11s/^# \?//p' "$0" >&2
	exit 2
	;;
esac
