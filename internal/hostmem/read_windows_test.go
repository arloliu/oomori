package hostmem

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reader against what the system's own management interface reports, on the machine that runs the test.
// The two are read a moment apart, so the available amounts differ by what was allocated between.
func TestHostMemoryOnThisMachine(t *testing.T) {
	total, available, err := read()
	require.NoError(t, err)

	// TotalPhysicalMemory is in bytes, FreePhysicalMemory in KiB.
	script := "(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory; (Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory"
	out, err := exec.CommandContext(t.Context(), "powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	require.NoError(t, err)
	fields := strings.Fields(string(out))
	require.Len(t, fields, 2, "%s", out)
	wantTotal, err := strconv.ParseUint(fields[0], 10, 64)
	require.NoError(t, err)
	freeKiB, err := strconv.ParseUint(fields[1], 10, 64)
	require.NoError(t, err)
	t.Logf("total %d, available %d; the management interface: total %d, free %d", total, available, wantTotal, freeKiB*1024)

	assert.Equal(t, wantTotal, total)
	assert.Positive(t, available)
	assert.LessOrEqual(t, available, total)
	assert.InDelta(t, float64(freeKiB*1024), float64(available), float64(total)/10)
}
