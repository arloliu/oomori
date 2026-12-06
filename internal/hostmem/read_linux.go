package hostmem

import "github.com/arloliu/oomori/internal/cgroup"

// read is the Reader of Linux: /proc/meminfo.
func read() (total, available uint64, err error) {
	f, err := cgroup.OpenFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = f.Close() }()

	return FromMeminfo(f)
}

// Default returns the reader of this system.
func Default() Reader {
	return read
}
