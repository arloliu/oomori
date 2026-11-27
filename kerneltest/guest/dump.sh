# shellcheck shell=sh
# Runs inside a container, under busybox sh, fed on standard input by kubectl exec.
# Prints, unedited, everything the process can see of its memory cgroup, on cgroup v1 or v2.

sec() {
	echo
	echo "### $*"
}

if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
	base=/sys/fs/cgroup
	p=$(awk -F: '$1 == 0 { print $3 }' /proc/self/cgroup)
	limit=memory.max
	usage=memory.current
	files="cgroup.controllers cgroup.type memory.max memory.high memory.min memory.low
		memory.current memory.peak memory.swap.max memory.swap.current
		memory.events memory.events.local memory.pressure memory.oom.group memory.stat"
else
	base=/sys/fs/cgroup/memory
	p=$(awk -F: '$2 ~ /(^|,)memory(,|$)/ { print $3 }' /proc/self/cgroup)
	limit=memory.limit_in_bytes
	usage=memory.usage_in_bytes
	files="memory.limit_in_bytes memory.soft_limit_in_bytes memory.memsw.limit_in_bytes
		memory.usage_in_bytes memory.max_usage_in_bytes memory.failcnt
		memory.use_hierarchy memory.oom_control memory.swappiness
		memory.kmem.limit_in_bytes memory.kmem.usage_in_bytes memory.stat"
fi

sec /proc/self/cgroup
cat /proc/self/cgroup
sec /proc/1/cgroup
cat /proc/1/cgroup
sec "/proc/self/mountinfo (cgroup lines)"
grep cgroup /proc/self/mountinfo
sec "ls -la /sys/fs/cgroup"
ls -la /sys/fs/cgroup
if [ "$base" != /sys/fs/cgroup ]; then
	sec "ls -la $base"
	ls -la "$base"
fi
sec "directories under $base, two levels"
find "$base" -maxdepth 2 -type d | head -40

for f in $files; do
	sec "$base/$f"
	cat "$base/$f" 2>&1
done

# Every level from the path the process is told it is in, joined to the mount point as it stands,
# up to the mount point itself.
# Where the mount shows only a part of the hierarchy, the joined path does not exist, and that is the finding.
sec "walk up from the path in /proc/self/cgroup"
while :; do
	d=$base${p%/}
	echo "${p:-/} limit=$(cat "$d/$limit" 2>&1) usage=$(cat "$d/$usage" 2>&1)"
	[ -z "${p%/}" ] && break
	p=${p%/*}
done

sec /proc/meminfo
cat /proc/meminfo

# The rule under test: take the path relative to the root field of the memory mount,
# then join it to the mount point.
# The last matching mount wins, because a later mount covers an earlier one.
sec "path resolution"
if [ "$base" = /sys/fs/cgroup ]; then
	want='fs == "cgroup2"'
else
	want='fs == "cgroup" && ("," opts ",") ~ /,memory,/'
fi
# shellcheck disable=SC2046 # split into the two fields; mountinfo escapes a space in a path
set -- $(awk '{ for (i = 7; i <= NF; i++) if ($i == "-") { fs = $(i + 1); opts = $(i + 3) } }
	'"$want"' { root = $4; mp = $5 } END { print root, mp }' /proc/self/mountinfo)
root=$1
mp=$2
p=$(awk -F: -v v1="$([ "$base" = /sys/fs/cgroup ] || echo 1)" \
	'(v1 && $2 ~ /(^|,)memory(,|$)/) || (!v1 && $1 == 0) { print $3 }' /proc/self/cgroup)
if [ "$root" = / ]; then
	rel=$p
elif [ "$p" = "$root" ]; then
	rel=
else
	case $p in
	"$root"/*) rel=${p#"$root"} ;;
	*) rel=UNCOVERED ;;
	esac
fi
echo "path=$p"
echo "mount root=$root"
echo "mount point=$mp"

# Every level that can be read, from the resolved directory up to the mount point.
limits=
levels=0
if [ "$rel" = UNCOVERED ]; then
	dir=
	state=uncovered
else
	dir=$mp${rel%/}
	state=missing
	[ -d "$dir" ] && state=exists
	d=$dir
	while [ "$state" = exists ]; do
		l=$(cat "$d/$limit" 2>/dev/null || echo unreadable)
		echo "level $d $limit=$l $usage=$(cat "$d/$usage" 2>/dev/null || echo unreadable)"
		limits=$limits${limits:+,}$l
		levels=$((levels + 1))
		[ "$d" = "$mp" ] && break
		d=${d%/*}
	done
fi
hier=$(awk '$1 == "hierarchical_memory_limit" { print $2 }' "${dir:-/nonexistent}/memory.stat" 2>/dev/null)
echo "SUMMARY inside path=$p root=$root mount=$mp resolved=$state levels=$levels limits=${limits:-none} hierarchical=${hier:-absent}"
