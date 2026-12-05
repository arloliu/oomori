package oomori

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vmStat returns the page size and the counts of pages that the vm_stat program prints, by their labels.
func vmStat(t *testing.T) (pageSize uint64, pages map[string]uint64) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "vm_stat").Output()
	require.NoError(t, err)

	m := regexp.MustCompile(`page size of (\d+) bytes`).FindSubmatch(out)
	require.NotNil(t, m, "%s", out)
	pageSize, err = strconv.ParseUint(string(m[1]), 10, 64)
	require.NoError(t, err)

	pages = map[string]uint64{}
	for _, line := range regexp.MustCompile(`(?m)^"?([A-Za-z -]+)"?:\s+(\d+)\.$`).FindAllSubmatch(out, -1) {
		n, err := strconv.ParseUint(string(line[2]), 10, 64)
		require.NoError(t, err)
		pages[string(line[1])] = n
	}

	return pageSize, pages
}

// The reader against what the system's own programs print, on the machine that runs the test.
// The two are read a moment apart, so the available amounts differ by what was allocated between.
func TestHostMemoryOnThisMachine(t *testing.T) {
	total, available, err := hostMemory()
	require.NoError(t, err)

	out, err := exec.CommandContext(t.Context(), "sysctl", "-n", "hw.memsize").Output()
	require.NoError(t, err)
	want, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	require.NoError(t, err)
	assert.Equal(t, want, total)

	pageSize, pages := vmStat(t)
	for _, label := range []string{"Pages free", "File-backed pages", "Pages purgeable", "Pages inactive", "Pages speculative"} {
		require.Contains(t, pages, label)
	}
	same := (pages["Pages free"] + pages["File-backed pages"] + pages["Pages purgeable"]) * pageSize
	inactive := (pages["Pages free"] + pages["Pages speculative"] + pages["Pages inactive"]) * pageSize
	t.Logf("total %d, available %d; the same counts from vm_stat %d; free, speculative and inactive pages %d",
		total, available, same, inactive)

	assert.Positive(t, available)
	assert.LessOrEqual(t, available, total)
	assert.InDelta(t, float64(same), float64(available), float64(total)/10)
}
