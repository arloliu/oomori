// Package cgrouptest builds fixtures for the resolution of a cgroup:
// a real tree of directories and files under a temporary directory, the text of the two files of /proc,
// and a statement of which mount each path is on.
//
// The tree is real so that an open that must not follow a symbolic link is refused by the kernel, not by a fake.
// Only the mount ID is stated, because a test cannot mount anything.
package cgrouptest

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Tree is one fixture.
// Its paths are written as the process would see them, such as /sys/fs/cgroup/memory;
// the tree keeps them under a temporary directory.
// It implements the Source of package cgroup.
type Tree struct {
	t    testing.TB
	root string

	mu        sync.Mutex
	cgroup    string
	mountinfo []string
	reads     int
	mounts    map[string]int
	unknown   map[string]bool
	after     map[string]func()
}

// New returns an empty fixture.
//
// Parameters:
//   - cgroup: the text of /proc/self/cgroup
//   - mountinfo: the text of /proc/self/mountinfo, one for each read; the last one repeats
func New(t testing.TB, cgroup string, mountinfo ...string) *Tree {
	t.Helper()

	return &Tree{
		t: t, root: t.TempDir(), cgroup: cgroup, mountinfo: mountinfo,
		mounts: map[string]int{}, unknown: map[string]bool{}, after: map[string]func(){},
	}
}

// Path returns where the tree keeps the fixture path p.
func (tr *Tree) Path(p string) string {
	return filepath.Join(tr.root, p)
}

// Dir creates the directory p and those above it.
func (tr *Tree) Dir(p string) *Tree {
	tr.t.Helper()
	if err := os.MkdirAll(tr.Path(p), 0o750); err != nil {
		tr.t.Fatal(err)
	}

	return tr
}

// File creates the file p with the given text, and the directories above it.
func (tr *Tree) File(p, text string) *Tree {
	tr.t.Helper()
	tr.Dir(path.Dir(p))
	if err := os.WriteFile(tr.Path(p), []byte(text), 0o600); err != nil {
		tr.t.Fatal(err)
	}

	return tr
}

// Link creates a symbolic link at p that leads to the fixture path target.
func (tr *Tree) Link(p, target string) *Tree {
	tr.t.Helper()
	tr.Dir(path.Dir(p))
	if err := os.Symlink(tr.Path(target), tr.Path(p)); err != nil {
		tr.t.Fatal(err)
	}

	return tr
}

// On states that p is on the mount with the given ID, and so is everything below p that states no mount of its own.
func (tr *Tree) On(p string, id int) *Tree {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.mounts[p] = id

	return tr
}

// NoMountID makes the mount ID of p unreadable.
func (tr *Tree) NoMountID(p string) *Tree {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.unknown[p] = true

	return tr
}

// After runs fn once, straight after the mount ID of p was given out.
// A test uses it to change the fixture between two steps of a resolution.
func (tr *Tree) After(p string, fn func()) *Tree {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.after[p] = fn

	return tr
}

// SetCgroup replaces the text of /proc/self/cgroup, as when the process is moved to another cgroup.
func (tr *Tree) SetCgroup(text string) *Tree {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.cgroup = text

	return tr
}

// MountinfoReads returns how many times /proc/self/mountinfo was read.
func (tr *Tree) MountinfoReads() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	return tr.reads
}

// V1Level creates the files a cgroup v1 level is read through, in the directory dir.
// Its tasks lists the test process, as the process's own level would.
func (tr *Tree) V1Level(dir, limit, usage, stat string) *Tree {
	tr.t.Helper()

	return tr.File(dir+"/memory.limit_in_bytes", limit+"\n").
		File(dir+"/memory.usage_in_bytes", usage+"\n").
		File(dir+"/memory.stat", stat).
		File(dir+"/memory.use_hierarchy", "1\n").
		File(dir+"/tasks", fmt.Sprintf("%d\n", os.Getpid()))
}

// V2Level creates the files a cgroup v2 level with the memory controller is read through, in the directory dir.
func (tr *Tree) V2Level(dir, limit, usage, stat string) *Tree {
	tr.t.Helper()

	return tr.File(dir+"/cgroup.controllers", "cpuset cpu io memory hugetlb pids rdma misc\n").
		File(dir+"/memory.max", limit+"\n").
		File(dir+"/memory.current", usage+"\n").
		File(dir+"/memory.stat", stat)
}

// ProcCgroup returns the text of /proc/self/cgroup.
func (tr *Tree) ProcCgroup() (io.ReadCloser, error) {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	return io.NopCloser(strings.NewReader(tr.cgroup)), nil
}

// Mountinfo returns the text of the next read of /proc/self/mountinfo, with every mount point moved into the tree.
func (tr *Tree) Mountinfo() (io.ReadCloser, error) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.mountinfo) == 0 {
		return nil, errors.New("the fixture has no mountinfo")
	}
	text := tr.mountinfo[min(tr.reads, len(tr.mountinfo)-1)]
	tr.reads++

	var b strings.Builder
	for line := range strings.Lines(text) {
		f := strings.Split(line, " ")
		if len(f) > 4 && strings.HasPrefix(f[4], "/") {
			f[4] = strings.TrimSuffix(tr.root+f[4], "/")
		}
		b.WriteString(strings.Join(f, " "))
	}

	return io.NopCloser(strings.NewReader(b.String())), nil
}

// MountID returns the mount the fixture states for the open directory or file.
// It finds the path by the inode, so it does not depend on the name the file was opened under.
func (tr *Tree) MountID(f *os.File) (int, error) {
	p, err := tr.pathOf(f)
	if err != nil {
		return 0, err
	}

	tr.mu.Lock()
	fn := tr.after[p]
	delete(tr.after, p)
	id, err := tr.stated(p)
	tr.mu.Unlock()

	if fn != nil {
		fn()
	}

	return id, err
}

// stated returns the mount of p: its own, or that of the nearest directory above it that states one.
func (tr *Tree) stated(p string) (int, error) {
	if tr.unknown[p] {
		return 0, fmt.Errorf("the fixture makes the mount ID of %s unreadable", p)
	}
	for q := p; ; q = path.Dir(q) {
		if id, ok := tr.mounts[q]; ok {
			return id, nil
		}
		if q == "/" {
			return 0, fmt.Errorf("the fixture states no mount for %s", p)
		}
	}
}

// pathOf returns the fixture path of an open file of the tree.
func (tr *Tree) pathOf(f *os.File) (string, error) {
	want, err := f.Stat()
	if err != nil {
		return "", err
	}
	found := ""
	err = filepath.WalkDir(tr.root, func(p string, d fs.DirEntry, err error) error {
		// A directory a test made unreadable is passed over: the file asked for is not in it.
		if errors.Is(err, fs.ErrPermission) {
			return fs.SkipDir
		}
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if os.SameFile(want, info) {
			found = "/" + strings.TrimPrefix(strings.TrimPrefix(p, tr.root), "/")

			return fs.SkipAll
		}

		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("%s is not in the tree of the fixture", f.Name())
	}

	return found, nil
}
