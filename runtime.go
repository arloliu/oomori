package oomori

import (
	"fmt"
	"runtime/metrics"
)

// runtimeReader reads the Go runtime for one sample.
type runtimeReader func() (goRuntime, error)

// newRuntimeReader returns a reader of runtime/metrics that reuses its samples, so a read allocates nothing.
// Only the sampler calls it, so it needs no lock.
func newRuntimeReader() runtimeReader {
	samples := []metrics.Sample{
		{Name: "/gc/gomemlimit:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
	}

	return func() (goRuntime, error) {
		metrics.Read(samples)
		for _, s := range samples {
			if s.Value.Kind() != metrics.KindUint64 {
				return goRuntime{}, fmt.Errorf("runtime metric %s is not supported", s.Name)
			}
		}

		return goRuntime{
			limit:    samples[0].Value.Uint64(),
			total:    samples[1].Value.Uint64(),
			released: samples[2].Value.Uint64(),
			objects:  samples[3].Value.Uint64(),
			heapFree: samples[4].Value.Uint64(),
			live:     samples[5].Value.Uint64(),
			cycles:   samples[6].Value.Uint64(),
		}, nil
	}
}
