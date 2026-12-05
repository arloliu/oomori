package cgroup

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func TestWithText(t *testing.T) {
	t.Parallel()

	read := func(text string, limit int) (string, error) {
		var got string
		// One byte a read, so that the buffer is filled over many reads.
		err := WithText(iotest.OneByteReader(strings.NewReader(text)), limit, func(b []byte) error {
			got = string(b)

			return nil
		})

		return got, err
	}

	long := strings.Repeat("x", 3*4096)
	got, err := read(long, len(long))
	require.NoError(t, err)
	require.Equal(t, long, got, "a text larger than the buffer started with, and as large as its bound")

	// A buffer that held a longer text gives none of it to the next.
	got, err = read("7\n", maxValue)
	require.NoError(t, err)
	require.Equal(t, "7\n", got)

	_, err = read(long, len(long)-1)
	require.ErrorIs(t, err, errTooLarge)

	// A reader may return its last bytes together with io.EOF: the bound holds for it too.
	atOnce := func(text string, limit int) error {
		return WithText(iotest.DataErrReader(strings.NewReader(text)), limit, func([]byte) error { return nil })
	}
	require.NoError(t, atOnce(strings.Repeat("x", maxValue), maxValue), "as large as the bound")
	require.ErrorIs(t, atOnce(strings.Repeat("x", maxValue+1), maxValue), errTooLarge, "one byte above the bound")
	_, err = ParseNumber(iotest.DataErrReader(strings.NewReader(strings.Repeat("0", maxValue) + "1")))
	require.ErrorIs(t, err, errTooLarge, "a number of one byte too many is not parsed")

	failed := errors.New("failed")
	err = WithText(iotest.ErrReader(failed), maxValue, func([]byte) error { return nil })
	require.ErrorIs(t, err, failed)

	err = WithText(strings.NewReader("1"), maxValue, func([]byte) error { return failed })
	require.ErrorIs(t, err, failed, "what parse returns")
}

// The files of every sample are parsed without garbage of the size of what was read.
func TestSampleParsersAllocateLittle(t *testing.T) {
	stat := []byte(strings.Repeat("anon 409600\n", 50) + "inactive_file 4096\n")
	r := bytes.NewReader(nil)
	allocs := testing.AllocsPerRun(100, func() {
		r.Reset(stat)
		if _, err := ParseStat(r, "inactive_file"); err != nil {
			t.Fatal(err)
		}
		r.Reset([]byte("268435456\n"))
		if _, err := ParseNumber(r); err != nil {
			t.Fatal(err)
		}
		r.Reset([]byte("max\n"))
		if _, _, err := ParseMax(r); err != nil {
			t.Fatal(err)
		}
	})
	// The values of ParseStat and what it found; a run that the collector emptied the pool in allocates a buffer.
	require.LessOrEqual(t, allocs, 4.0)
}
