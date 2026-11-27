package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Kernel 6.17.0-35, cgroup v2, a login session on the host.
// The lines are from one read of the two files; mountinfo is cut to the entries on the way to the cgroup mount.
const (
	v2HostCgroup    = "0::/user.slice/user-1000.slice/session-c2.scope\n"
	v2HostMountinfo = `803 524 0:24 / /sys ro,nosuid,nodev,noexec,relatime - sysfs sysfs rw
806 803 0:31 / /sys/fs/cgroup ro,nosuid,nodev,noexec,relatime - cgroup2 cgroup2 rw,nsdelegate,memory_recursiveprot
813 524 0:25 / /proc ro,nosuid,nodev,noexec,relatime - proc proc rw
`
)

// Kernel 6.8.0-147, cgroup v2, a container of a pod in its own cgroup namespace,
// from docs/research/2026-11-25-k8s-1.31-pod-visibility.md.
const (
	v2ContainerCgroup    = "0::/\n"
	v2ContainerMountinfo = "1513 1512 0:28 / /sys/fs/cgroup ro,nosuid,nodev,noexec,relatime - cgroup2 cgroup rw\n"
)

// Kernel 5.4.0-216, the hybrid layout of Ubuntu 20.04, a login session on the node.
// Composed, not captured: no run recorded the two files of a process on the node.
// The hierarchy numbers, the device numbers and the peer groups are the ones the containers of that node showed;
// the mount IDs, the session path and the unified mount are the layout systemd sets up there.
const (
	hybridNodeCgroup = `12:pids:/user.slice/user-1000.slice/session-1.scope
11:devices:/user.slice
10:memory:/user.slice/user-1000.slice/session-1.scope
8:hugetlb:/
5:cpu,cpuacct:/user.slice
2:net_cls,net_prio:/
1:name=systemd:/user.slice/user-1000.slice/session-1.scope
0::/user.slice/user-1000.slice/session-1.scope
`
	hybridNodeMountinfo = `35 25 0:29 / /sys/fs/cgroup ro,nosuid,nodev,noexec shared:9 - tmpfs tmpfs ro,mode=755
36 35 0:30 / /sys/fs/cgroup/unified rw,nosuid,nodev,noexec,relatime shared:10 - cgroup2 cgroup2 rw,nsdelegate
37 35 0:31 / /sys/fs/cgroup/systemd rw,nosuid,nodev,noexec,relatime shared:11 - cgroup cgroup rw,xattr,name=systemd
46 35 0:40 / /sys/fs/cgroup/hugetlb rw,nosuid,nodev,noexec,relatime shared:21 - cgroup cgroup rw,hugetlb
48 35 0:42 / /sys/fs/cgroup/memory rw,nosuid,nodev,noexec,relatime shared:23 - cgroup cgroup rw,memory
`
)

// Kernel 5.4.0-216, cgroup v1, a container of a pod in the cgroup namespace of the node,
// from the run behind docs/research/2026-11-25-k8s-1.23-pod-visibility.md, cut to four controllers.
// The root field of the memory mount is the path of the process, and no cgroup2 mount is in the container.
const (
	v1ContainerPath = "/kubepods.slice/kubepods-pod0d267132_1a29_4015_a637_c4abfc078337.slice" +
		"/cri-containerd-bd29ec9af714edc547bbeaf58ff3f5314bdc4ce4fa5b062c5fdc1eedc7f4cc07.scope"
	v1ContainerCgroup = "10:memory:" + v1ContainerPath + "\n" +
		"8:hugetlb:" + v1ContainerPath + "\n" +
		"5:cpu,cpuacct:" + v1ContainerPath + "\n" +
		"1:name=systemd:" + v1ContainerPath + "\n" +
		"0::" + v1ContainerPath + "\n"
	v1ContainerMountinfo = "2619 2618 0:279 / /sys/fs/cgroup rw,nosuid,nodev,noexec,relatime - tmpfs tmpfs rw,mode=755\n" +
		"2627 2619 0:40 " + v1ContainerPath + " /sys/fs/cgroup/hugetlb ro,nosuid,nodev,noexec,relatime master:21 - cgroup cgroup rw,hugetlb\n" +
		"2629 2619 0:42 " + v1ContainerPath + " /sys/fs/cgroup/memory ro,nosuid,nodev,noexec,relatime master:23 - cgroup cgroup rw,memory\n"
)

func TestLocate(t *testing.T) {
	t.Parallel()

	session := []string{"user.slice", "user-1000.slice", "session-c2.scope"}
	tests := []struct {
		name      string
		cgroup    string
		mountinfo string
		override  string
		version   int
		path      string
		// One entry per candidate: its mount ID, its mount point, the directory of the own level and every level it shows.
		cands [][]string
	}{
		{
			name: "cgroup v2 on a host", cgroup: v2HostCgroup, mountinfo: v2HostMountinfo,
			version: 2, path: "/" + strings.Join(session, "/"),
			cands: [][]string{{
				"806", "/sys/fs/cgroup", "/sys/fs/cgroup/" + strings.Join(session, "/"),
				"/", "/user.slice", "/user.slice/user-1000.slice", "/" + strings.Join(session, "/"),
			}},
		},
		{
			name: "cgroup v2 in a container's own namespace", cgroup: v2ContainerCgroup, mountinfo: v2ContainerMountinfo,
			version: 2, path: "/",
			cands: [][]string{{"1513", "/sys/fs/cgroup", "/sys/fs/cgroup", "/"}},
		},
		{
			name:   "hybrid layout on the node: the memory line decides and the cgroup2 mount is not used",
			cgroup: hybridNodeCgroup, mountinfo: hybridNodeMountinfo,
			version: 1, path: "/user.slice/user-1000.slice/session-1.scope",
			cands: [][]string{{
				"48", "/sys/fs/cgroup/memory", "/sys/fs/cgroup/memory/user.slice/user-1000.slice/session-1.scope",
				"/", "/user.slice", "/user.slice/user-1000.slice", "/user.slice/user-1000.slice/session-1.scope",
			}},
		},
		{
			name:   "cgroup v1 container: the root field equals the path, so the own level is the mount point",
			cgroup: v1ContainerCgroup, mountinfo: v1ContainerMountinfo,
			version: 1, path: v1ContainerPath,
			cands: [][]string{{"2629", "/sys/fs/cgroup/memory", "/sys/fs/cgroup/memory", v1ContainerPath}},
		},
		{
			name:   "hybrid layout without its memory mount: no candidate, and cgroup v2 is not tried",
			cgroup: hybridNodeCgroup, mountinfo: strings.Join(strings.SplitAfter(hybridNodeMountinfo, "\n")[:4], ""),
			version: 1, path: "/user.slice/user-1000.slice/session-1.scope",
		},
		{
			name: "an override replaces the path and keeps the version", cgroup: v2HostCgroup, mountinfo: v2HostMountinfo,
			override: "/user.slice", version: 2, path: "/user.slice",
			cands: [][]string{{"806", "/sys/fs/cgroup", "/sys/fs/cgroup/user.slice", "/", "/user.slice"}},
		},
		// The cases below are written by hand to the format of the kernels above; no measured layout has them.
		{
			name:   "controllers and mount options are matched as whole names",
			cgroup: "7:memory_recursiveprot:/wrong\n4:memory,hugetlb:/a/b\n0::/wrong\n",
			mountinfo: "20 1 0:20 / /not/memory rw - cgroup cgroup rw,memory_recursiveprot\n" +
				"21 1 0:21 / /both rw shared:3 master:4 - cgroup cgroup rw,memory,hugetlb\n",
			version: 1, path: "/a/b",
			cands: [][]string{{"21", "/both", "/both/a/b", "/", "/a", "/a/b"}},
		},
		{
			name:   "a root field is a prefix by whole components, and one with .. is skipped",
			cgroup: "0::/foo/bar:baz\n",
			mountinfo: "30 1 0:30 /fo /partial rw - cgroup2 cgroup2 rw\n" +
				"31 1 0:30 /foobar /sibling rw - cgroup2 cgroup2 rw\n" +
				"32 1 0:30 /.. /outside rw - cgroup2 cgroup2 rw\n" +
				"33 1 0:30 /foo /with\\040space rw - cgroup2 cgroup2 rw\n" +
				"34 1 0:30 /foo/bar:baz /leaf rw - cgroup2 cgroup2 rw\n",
			version: 2, path: "/foo/bar:baz",
			cands: [][]string{
				{"33", "/with space", "/with space/bar:baz", "/foo", "/foo/bar:baz"},
				{"34", "/leaf", "/leaf", "/foo/bar:baz"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loc, err := locate(tt.cgroup, tt.mountinfo, tt.override)
			if err != nil {
				t.Fatal(err)
			}
			if loc.version != tt.version || loc.path != tt.path {
				t.Errorf("got v%d %s, want v%d %s", loc.version, loc.path, tt.version, tt.path)
			}
			var got [][]string
			for _, c := range loc.cands {
				row := []string{strconv.Itoa(c.id), c.point, c.directory()}
				for i := range len(c.rest) + 1 {
					row = append(row, c.level(i))
				}
				got = append(got, row)
			}
			if !slices.EqualFunc(got, tt.cands, slices.Equal[[]string]) {
				t.Errorf("candidates:\n got %q\nwant %q", got, tt.cands)
			}
		})
	}
}

func TestLocateRefuses(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, cgroup, override string }{
		{name: "no line of the memory controller and no 0:: line", cgroup: "1:name=systemd:/a\n"},
		{name: "a path outside the root of the cgroup namespace", cgroup: "0::/../other\n"},
		{name: "a path with a . component", cgroup: "0::/a/./b\n"},
		{name: "an override that is not absolute", cgroup: v2HostCgroup, override: "user.slice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if loc, err := locate(tt.cgroup, v2HostMountinfo, tt.override); err == nil {
				t.Errorf("got %+v, want an error", loc)
			}
		})
	}
}

func TestFilesOf(t *testing.T) {
	t.Parallel()

	v1 := []string{"memory.limit_in_bytes", "memory.usage_in_bytes", "memory.stat", "memory.use_hierarchy"}
	v2 := []string{"cgroup.controllers", "memory.max", "memory.current", "memory.stat"}
	if got := filesOf(1); !slices.Equal(got.all, v1) || got.usage != v1[1] {
		t.Errorf("cgroup v1: got %+v", got)
	}
	if got := filesOf(2); !slices.Equal(got.all, v2) || got.usage != v2[2] {
		t.Errorf("cgroup v2: got %+v", got)
	}
}

func TestParseMountID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		fdinfo string
		want   int
		fails  bool
	}{
		{name: "kernel 6.17, with the inode line", fdinfo: "pos:\t0\nflags:\t0100000\nmnt_id:\t532\nino:\t5\n", want: 532},
		// Written by hand to the format of 5.4, which has no inode line; the guests have not been read yet.
		{name: "the format of kernel 5.4", fdinfo: "pos:\t0\nflags:\t02100000\nmnt_id:\t48\n", want: 48},
		{name: "no mount ID", fdinfo: "pos:\t0\nflags:\t0100000\n", fails: true},
		{name: "a mount ID that is not a number", fdinfo: "pos:\t0\nmnt_id:\tx\n", fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseMountID(tt.fdinfo)
			if (err != nil) != tt.fails || got != tt.want {
				t.Errorf("got %d, %v", got, err)
			}
		})
	}
}

func TestNumber(t *testing.T) {
	t.Parallel()

	// Kernel 6.17, the first lines of memory.stat of a session scope.
	stat := "anon 113905664\nfile 1437696000\nkernel 39337984\ninactive_anon 0\n"
	tests := []struct {
		name, text, key string
		want            int64
		line            string
	}{
		{name: "a file of one number", text: "268435456\n", want: 268435456, line: "268435456"},
		{name: "a key of memory.stat", text: stat, key: "anon", want: 113905664, line: "anon 113905664"},
		{name: "a key that is the start of another", text: stat, key: "inactive", want: -1, line: "anon 113905664"},
		{name: "a file that only poses as memory.stat", text: "424242\n", key: "anon", want: 424242, line: "424242"},
		{name: "no limit on cgroup v2", text: "max\n", want: -1, line: "max"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := statLine(tt.text, tt.key); got != tt.line {
				t.Errorf("line: got %q, want %q", got, tt.line)
			}
			got, err := number(tt.text, tt.key)
			if err != nil {
				got = -1
			}
			if got != tt.want {
				t.Errorf("number: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestOffMount(t *testing.T) {
	t.Parallel()

	names := []string{"memory.max", "memory.current"}
	tests := []struct {
		name   string
		levels []level
		fails  bool
	}{
		{name: "everything on the mount", levels: []level{{dirID: 7}, {dirID: 7, fileIDs: []int{7, 7}}}},
		{name: "a mount over a directory", levels: []level{{dirID: 7}, {dirID: 9, fileIDs: []int{9, 9}}}, fails: true},
		{name: "a mount over one file", levels: []level{{dirID: 7, fileIDs: []int{7, 9}}}, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := offMount(tt.levels, names, 7); (err != nil) != tt.fails {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestUnderCgroup(t *testing.T) {
	// The host fixture with a file bound over memory.max, a tmpfs at a sibling with a longer name, and the mount point covered.
	covered := v2HostMountinfo +
		"900 806 0:50 /fake /sys/fs/cgroup/user.slice/memory.max rw - tmpfs tmpfs rw\n" +
		"901 803 0:51 / /sys/fs/cgroupx rw - tmpfs tmpfs rw\n"
	got := underCgroup(covered, nil)
	want := []string{
		"806 803 0:31 / /sys/fs/cgroup ro,nosuid,nodev,noexec,relatime - cgroup2 cgroup2 rw,nsdelegate,memory_recursiveprot",
		"900 806 0:50 /fake /sys/fs/cgroup/user.slice/memory.max rw - tmpfs tmpfs rw",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("underCgroup = %q, want %q", got, want)
	}

	// With the cgroup mount gone, a mount at its old point still counts when the point was seen before.
	gone := "902 803 0:52 / /sys/fs/cgroup rw - tmpfs tmpfs rw\n"
	if got := underCgroup(gone, nil); len(got) != 0 {
		t.Fatalf("underCgroup without points = %q, want none", got)
	}
	if got := underCgroup(gone, []string{"/sys/fs/cgroup"}); len(got) != 1 {
		t.Fatalf("underCgroup with the old point = %q, want the tmpfs", got)
	}
}
