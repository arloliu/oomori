#!/usr/bin/env bash
# Runs as root inside the guest, next to the resolve probe.
# Docker must already be there; vm.sh containers installs it.
#
# Usage: resolve.sh
#
# Runs oomori's own resolver under real mounts and checks which mount supplied which level.
# It makes two cgroups with limits, and every scenario runs in a mount namespace of its own:
# the mounts end with the namespace however the scenario ends, and systemd on the node never sees them.
# The output also holds the text the parser fixtures are taken from.
set -euo pipefail

image=docker.io/library/busybox:1.36
dir=$(cd "$(dirname "$0")" && pwd)
probe=$dir/resolve
# A real limit is a whole number of pages, so this value cannot be one.
fake=424242
parent_limit=536870912
leaf_limit=268435456
container_limit=256m

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	version=2
	base=/sys/fs/cgroup
	limit=memory.max
	files=(cgroup.controllers memory.max memory.current memory.stat)
	cgroup_mount=(-t cgroup2 none)
else
	version=1
	base=/sys/fs/cgroup/memory
	limit=memory.limit_in_bytes
	files=(memory.limit_in_bytes memory.usage_in_bytes memory.stat memory.use_hierarchy)
	cgroup_mount=(-t cgroup -o memory none)
fi
top=oomori-resolve
plain=oomori-nomem

sec() {
	echo
	echo "## $*"
}

# expect WHAT PATTERN: some line of the last answer has to match.
expect() {
	if grep -Eq -- "$2" <<<"$answer"; then
		echo "OK $1"
	else
		echo "FAIL $1"
		failed=1
	fi
}

# refuse WHAT PATTERN: no line of the last answer may match.
refuse() {
	if grep -Eq -- "$2" <<<"$answer"; then
		echo "FAIL $1"
		failed=1
	else
		echo "OK $1"
	fi
}

# control WHAT COMMAND...: the scenario is in place only when the command succeeds.
control() {
	local what=$1
	shift
	if "$@"; then
		echo "OK control: $what"
	else
		echo "FAIL control: $what"
		failed=1
	fi
}

reads() {
	[ "$(cat "$1")" = "$2" ]
}

# mount_at POINT: the ID of the mount that is on top at POINT.
mount_at() {
	awk -v p="$1" '$5 == p { id = $1 } END { print id }' /proc/self/mountinfo
}

# run_probe [COMMAND...]: keeps what the probe prints as the last answer; without a command it runs the probe here.
# The probe ends with its available= line and exits 0 even when the library returned an error,
# so one that was killed or stopped early is a failure whatever it printed before.
run_probe() {
	local status=0
	[ $# -gt 0 ] || set -- "$probe"
	answer=$("$@" 2>&1) || status=$?
	echo "$answer"
	if [ "$status" != 0 ] || ! grep -q '^available=' <<<"$answer"; then
		echo "FAIL the probe did not run to its end, status $status"
		failed=1
	fi
}

# level PATH ID: the pattern of a level that came through the mount ID.
level() {
	echo "^level path=$1 memory=(true|false) mount=$2 "
}

# fakes DIRECTORY: a file holding the fake value for every file a level is read through.
fakes() {
	local f
	for f in "${files[@]}"; do
		echo "$fake" >"$1/$f"
	done
}

host_total() {
	awk '$1 == "MemTotal:" { printf "%d", $2 * 1024 }' /proc/meminfo
}

baseline() {
	run_probe
	expect "the leaf, through the mount of the node" "$(level "/$top/leaf" "$node")"
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	expect "the root, through the mount of the node" "$(level / "$node")"
	expect "the leaf reads its limit" "^reading path=/$top/leaf limited=true limit=$leaf_limit "
	expect "the parent reads its limit" "^reading path=/$top limited=true limit=$parent_limit "
	expect "the total is the limit of the leaf" "^total=$leaf_limit err=<nil>\$"
	expect "the available memory has no error" '^available=[0-9]+ err=<nil>$'
}

# The process is in a cgroup v2 level that has no memory controller: its parent did not pass it down.
no_controller() {
	run_probe
	expect "the leaf is visible and has no memory files" "^level path=/$plain/leaf memory=false mount=$node "
	expect "its parent has memory files" "^level path=/$plain memory=true mount=$node "
	refuse "nothing is read at the leaf" "^reading path=/$plain/leaf "
	expect "the total is the limit of the parent" "^total=$parent_limit err=<nil>\$"
}

covered_by_tmpfs() {
	mount -t tmpfs cover "$base/$top/leaf"
	fakes "$base/$top/leaf"
	control "a read by path gives the covering file" reads "$base/$top/leaf/$limit" "$fake"
	run_probe
	refuse "the leaf is not a level" "^level path=/$top/leaf "
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	expect "the total is the limit of the parent" "^total=$parent_limit err=<nil>\$"
	refuse "the covering file is never read" "$fake"
}

covered_by_cgroup() {
	local over
	mount "${cgroup_mount[@]}" "$base/$top/leaf"
	over=$(mount_at "$base/$top/leaf")
	control "the covering mount shows the whole hierarchy" test -d "$base/$top/leaf/$top/leaf"
	control "the covering mount is another mount" test "$over" != "$node"
	run_probe
	expect "the leaf, through the covering mount" "$(level "/$top/leaf" "$over")"
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	expect "the total is the limit of the leaf" "^total=$leaf_limit err=<nil>\$"
}

all_covered() {
	mount -t tmpfs cover "$base"
	control "nothing of the hierarchy is left at its mount point" test ! -e "$base/$top"
	run_probe
	expect "no level is visible, and that is not an error" "^resolution version=$version path=/$top/leaf levels=0\$"
	expect "the total is the memory of the machine" "^total=$(host_total) err=<nil>\$"
}

moved_over() {
	local part
	mkdir "$scratch/part"
	mount --bind "$base/$top" "$scratch/part"
	part=$(mount_at "$scratch/part")
	mount --move "$scratch/part" "$base"
	control "the moved mount is on top at the mount point of the node" test "$(mount_at "$base")" = "$part"
	control "it shows the parent as its root" test -d "$base/leaf" -a ! -e "$base/$top"
	run_probe
	expect "the leaf, through the moved mount" "$(level "/$top/leaf" "$part")"
	expect "its parent, through the moved mount" "$(level "/$top" "$part")"
	refuse "the root is not a level: its mount lies underneath" '^level path=/ '
	expect "the total is the limit of the leaf" "^total=$leaf_limit err=<nil>\$"
}

on_the_way() {
	mount -t tmpfs cover "$base/$top"
	mkdir "$base/$top/leaf"
	fakes "$base/$top/leaf"
	control "a read by path gives the planted file" reads "$base/$top/leaf/$limit" "$fake"
	run_probe
	expect "the root, through the mount of the node" "$(level / "$node")"
	refuse "nothing below the mount on the way is a level" "^level path=/$top"
	expect "the total is the memory of the machine" "^total=$(host_total) err=<nil>\$"
	refuse "the planted file is never read" "$fake"
}

# A bind mount over one file of the leaf, for each file a level is read through:
# alone it is an error, and with a second mount that shows the level intact the second mount supplies the leaf.
file_covered() {
	local f second
	echo "$fake" >"$scratch/fake"
	mkdir "$scratch/second"
	for f in "${files[@]}"; do
		echo
		echo "# $f covered, one mount"
		mount --bind "$scratch/fake" "$base/$top/leaf/$f"
		control "a read by path gives the covering file" reads "$base/$top/leaf/$f" "$fake"
		run_probe
		expect "the resolution fails" '^resolution err=.*none shows all of its files on that mount'
		expect "the total is an error" '^total=0 err=[^<]'
		expect "the available memory is an error" '^available=0 err=[^<]'

		echo
		echo "# $f covered, and a second mount that shows the level intact"
		mount "${cgroup_mount[@]}" "$scratch/second"
		second=$(mount_at "$scratch/second")
		run_probe
		expect "the leaf, through the second mount" "$(level "/$top/leaf" "$second")"
		expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
		expect "the leaf reads its limit" "^reading path=/$top/leaf limited=true limit=$leaf_limit "
		expect "the total is the limit of the leaf" "^total=$leaf_limit err=<nil>\$"
		refuse "the covering file is never read" "$fake"
		umount "$scratch/second"
		umount "$base/$top/leaf/$f"
	done
}

# The leaf is covered on the mount of the node, so only the second mount could show it,
# and the mount point of the second mount is replaced by a symbolic link that leads onto that same mount.
# A cgroup file system takes no symbolic link, so the link cannot be a component below a mount point.
link_back() {
	local second
	sec "a symbolic link inside the cgroup file system"
	if ln -s /tmp "$base/$top/link" 2>&1; then
		echo "FAIL the cgroup file system took a symbolic link"
		failed=1
	else
		echo "OK the cgroup file system refuses a symbolic link"
	fi

	mkdir -p "$scratch/x/a"
	mount "${cgroup_mount[@]}" "$scratch/x/a"
	second=$(mount_at "$scratch/x/a")
	exec 9<"$scratch/x/a"
	mount -t tmpfs cover "$base/$top/leaf"
	fakes "$base/$top/leaf"
	mount -t tmpfs cover "$scratch/x"
	ln -s "/proc/$$/fd/9" "$scratch/x/a"
	control "mountinfo still names the second mount at its mount point" \
		grep -q "^$second .* $scratch/x/a " /proc/self/mountinfo
	control "the descriptor the link leads to is on the second mount" \
		grep -qx "mnt_id:[[:space:]]*$second" "/proc/$$/fdinfo/9"
	control "a read that follows the link gives the real limit of the leaf" \
		reads "$scratch/x/a/$top/leaf/$limit" "$leaf_limit"
	run_probe
	refuse "the leaf is not a level: the link is not followed" "^level path=/$top/leaf "
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	expect "the total is the limit of the parent" "^total=$parent_limit err=<nil>\$"
	refuse "the covering file is never read" "$fake"
	exec 9<&-
}

two_candidates() {
	local part
	mkdir "$scratch/leaf"
	mount --bind "$base/$top/leaf" "$scratch/leaf"
	part=$(mount_at "$scratch/leaf")
	mount -t tmpfs cover "$base/$top/leaf"
	fakes "$base/$top/leaf"
	control "through the mount of the node a read by path gives the covering file" \
		reads "$base/$top/leaf/$limit" "$fake"
	control "through the second mount it gives the real limit" reads "$scratch/leaf/$limit" "$leaf_limit"
	run_probe
	expect "the leaf, through the mount that shows only the leaf" "$(level "/$top/leaf" "$part")"
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	expect "the root, through the mount of the node" "$(level / "$node")"
	expect "the total is the limit of the leaf" "^total=$leaf_limit err=<nil>\$"
	refuse "the covering file is never read" "$fake"
}

# paused STEP ACTION: runs the probe held before the resolver's call STEP, runs ACTION there, then lets it go on.
# ACTION finds the probe's process ID in $held.
# What the probe prints is the last answer; the PAUSE line tells where the action came.
paused() {
	local step=$1 action=$2 line pid
	answer=
	mkfifo "$scratch/in" "$scratch/out"
	"$probe" -pause "$step" <"$scratch/in" >"$scratch/out" 2>&1 &
	pid=$!
	exec 3>"$scratch/in" 4<"$scratch/out"
	while IFS= read -r line <&4; do
		echo "$line"
		answer+=$line$'\n'
		[ "$line" = "PAUSE $step" ] && break
	done
	held=$pid
	"$action"
	echo >&3
	while IFS= read -r line <&4; do
		echo "$line"
		answer+=$line$'\n'
	done
	exec 3>&- 4<&-
	wait "$pid" || {
		echo "FAIL the probe exited with an error"
		failed=1
	}
	rm "$scratch/in" "$scratch/out"
}

# The rules below hold the resolver after its walk and before its second read of mountinfo.
move_candidate() {
	mkdir "$scratch/moved"
	control "the candidate moves to another mount point" mount --move "$base" "$scratch/moved"
}

moved_during_walk() {
	paused mountinfo2 move_candidate
	expect "the resolution fails" '^resolution err=.*changed in mountinfo during the walk'
	refuse "no level is reported, so the host terms are not given alone" '^level '
}

# A busy mount can only be taken off lazily; the directories the resolver holds keep it alive.
# Then new mounts are made, and none of them may get the ID of a mount the resolver still holds a directory on.
unmount_candidate() {
	local i ids reused=0
	control "the candidate is unmounted while the resolver holds directories on it" umount -l "$base"
	mkdir "$scratch/new"
	for i in $(seq 50); do
		mkdir "$scratch/new/$i"
		mount -t tmpfs new "$scratch/new/$i"
	done
	ids=$(sed -n 's/^mountid \([0-9]*\) of .*/\1/p' <<<"$answer" | sort -u)
	echo "held mount IDs: $(tr '\n' ' ' <<<"$ids")"
	for i in $ids; do
		awk -v id="$i" '$1 == id { found = 1 } END { exit !found }' /proc/self/mountinfo && reused=1
	done
	control "no new mount has the ID of a mount the resolver holds a directory on" test "$reused" = 0
}

unmounted_during_walk() {
	paused mountinfo2 unmount_candidate
	expect "the resolution fails" '^resolution err=.*changed in mountinfo during the walk'
	refuse "no level is reported, so the host terms are not given alone" '^level '
}

# No pass condition: the candidate's entry is unchanged, and what the resolution returns is recorded.
cover_candidate() {
	control "a tmpfs is mounted over the candidate's mount point" mount -t tmpfs cover "$base"
}

covered_during_walk() {
	paused mountinfo2 cover_candidate
}

# cgroup v2 has one superblock for the machine, and a mount of cgroup2 from the initial user namespace sets its options.
# The options are set first, so that the mount during the walk changes them.
reset_options() {
	mkdir "$scratch/again"
	control "a mount of cgroup2 elsewhere clears the options of the superblock" mount -t cgroup2 none "$scratch/again"
	control "the candidate's entry shows the cleared options" sh -c "grep ' $base ' /proc/self/mountinfo | grep -q ' cgroup2 [^ ]* rw\$'"
}

options_reset_during_walk() {
	control "the options are set" mount -o remount,nsdelegate,memory_recursiveprot "$base"
	paused mountinfo2 reset_options
	expect "the leaf, through the mount of the node" "$(level "/$top/leaf" "$node")"
	expect "its parent, through the mount of the node" "$(level "/$top" "$node")"
	refuse "the resolution does not fail" '^resolution err='
	# The options the node had, back for whatever runs next.
	mount -o remount,nsdelegate,memory_recursiveprot "$base"
}

# The probe's view of its own descriptors is taken away before the resolver asks for the first mount ID.
hide_fdinfo() {
	control "a tmpfs is mounted over the probe's fdinfo" mount -t tmpfs hide "/proc/$held/fdinfo"
}

mount_id_unreadable() {
	paused mountid1 hide_fdinfo
	expect "the resolution fails" '^resolution err='
	refuse "no level is reported" '^level '
}

# inside CGROUP SCENARIO: runs in the mount namespace of one scenario.
# The shell moves itself into the cgroup, so the probe resolves that cgroup as its own.
inside() {
	failed=0
	echo $$ >"$base/$1/cgroup.procs"
	node=$(mount_at "$base")
	# Mount points and planted files go on a tmpfs that ends with the namespace.
	mount -t tmpfs scratch "$scratch"
	"$2"
	return "$failed"
}

# scenario TITLE CGROUP FUNCTION
scenario() {
	sec "$1"
	unshare -m --propagation private bash "$dir/${0##*/}" inside "$2" "$3" || failed=1
}

# fdinfo SHELL...: the text of fdinfo for a directory and for a file of the memory hierarchy, as SHELL reads it.
# shellcheck disable=SC2016 # the script is for the other shell
fdinfo() {
	"$@" -c 'exec 9<"$0" 8<"$0/memory.stat" && cat /proc/$$/fdinfo/9 && echo "# a file" && cat /proc/$$/fdinfo/8' "$base"
}

in_container() {
	docker run --rm -v "$probe:/resolve:ro" --memory "$container_limit" "$image" "$@"
}

# make_cgroup DIRECTORY: makes a cgroup and notes it, the newest first.
# A cgroup that is already there belongs to another run, and this one stops without touching it.
make_cgroup() {
	mkdir "$1"
	made=("$1" "${made[@]}")
}

# Removes the cgroups this run made, the children first, and nothing else.
cleanup() {
	local d
	for d in "${made[@]}"; do
		rmdir "$d" || echo "left behind: $d" >&2
	done
	rmdir "$scratch"
	return 0
}

main() {
	if [ "$(id -u)" != 0 ]; then
		echo "resolve.sh has to run as root: it makes cgroups and mounts over them" >&2
		exit 1
	fi
	# Docker would make a directory in place of a binary that is not there.
	if [ ! -x "$probe" ]; then
		echo "no resolve binary beside this script; vm.sh builds and pushes it" >&2
		exit 1
	fi
	failed=0
	made=()
	scratch=$(mktemp -d)
	export scratch
	trap cleanup EXIT

	sec environment
	uname -r
	stat -fc 'cgroup file system: %T' /sys/fs/cgroup
	docker info --format 'docker {{.ServerVersion}}, cgroup driver {{.CgroupDriver}}'

	make_cgroup "$base/$top"
	if [ "$version" = 2 ]; then
		echo +memory >"$base/$top/cgroup.subtree_control"
		# No controller is passed down from this one, so its child has no memory files.
		make_cgroup "$base/$plain"
		make_cgroup "$base/$plain/leaf"
		echo "$parent_limit" >"$base/$plain/$limit"
	fi
	make_cgroup "$base/$top/leaf"
	echo "$parent_limit" >"$base/$top/$limit"
	echo "$leaf_limit" >"$base/$top/leaf/$limit"
	if [ "$version" = 1 ]; then
		local d
		for d in "$base" "$base/$top" "$base/$top/leaf"; do
			echo "$d/memory.use_hierarchy: $(cat "$d/memory.use_hierarchy")"
		done
	fi

	sec "fixture: /proc/self/cgroup on the node"
	cat /proc/self/cgroup
	sec "fixture: /proc/self/mountinfo on the node"
	cat /proc/self/mountinfo
	sec "fixture: fdinfo of a directory of the memory hierarchy on the node"
	fdinfo bash
	sec "fixture: /proc/self/cgroup in a container"
	in_container cat /proc/self/cgroup
	sec "fixture: /proc/self/mountinfo in a container"
	in_container cat /proc/self/mountinfo
	sec "fixture: fdinfo of a directory of the memory hierarchy in a container"
	fdinfo in_container sh

	sec "in a container, limit $container_limit, not privileged"
	run_probe in_container /resolve
	expect "some level is visible" '^level path=/'
	expect "the total is the limit of the container" '^total=268435456 err=<nil>$'
	expect "the available memory has no error" '^available=[0-9]+ err=<nil>$'

	scenario "on the node, no mount changed" "$top/leaf" baseline
	if [ "$version" = 2 ]; then
		scenario "a level without the memory controller" "$plain/leaf" no_controller
	fi
	scenario "the leaf covered by a tmpfs" "$top/leaf" covered_by_tmpfs
	scenario "the leaf covered by a second mount of the hierarchy" "$top/leaf" covered_by_cgroup
	scenario "the mount point of the hierarchy covered by a tmpfs" "$top/leaf" all_covered
	scenario "a mount of the parent moved over the mount point of the hierarchy" "$top/leaf" moved_over
	scenario "a tmpfs on the way to the leaf, with a planted leaf in it" "$top/leaf" on_the_way
	scenario "a bind mount over one file of the leaf" "$top/leaf" file_covered
	scenario "a symbolic link in place of a mount point, back onto that mount" "$top/leaf" link_back
	scenario "two mounts that each show part of the path" "$top/leaf" two_candidates
	scenario "the candidate moved after the walk, before the second read of mountinfo" "$top/leaf" moved_during_walk
	scenario "the candidate unmounted after the walk, then new mounts made" "$top/leaf" unmounted_during_walk
	scenario "a tmpfs mounted over the candidate after the walk" "$top/leaf" covered_during_walk
	scenario "the mount ID of an open directory cannot be read" "$top/leaf" mount_id_unreadable
	if [ "$version" = 2 ]; then
		scenario "the options of the cgroup2 superblock changed after the walk" "$top/leaf" options_reset_during_walk
	fi

	sec result
	if [ "$failed" = 0 ]; then
		echo "every check passed"
	else
		echo "some check FAILED"
	fi
	return "$failed"
}

case ${1:-} in
'') main ;;
inside) inside "$2" "$3" ;;
*)
	sed -n '5,10s/^# \?//p' "$0" >&2
	exit 2
	;;
esac
