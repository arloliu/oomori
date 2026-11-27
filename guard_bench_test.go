package oomori

import (
	"fmt"
	"sync"
	"testing"
)

func benchGuard(b *testing.B, host uint64) *guard {
	b.Helper()
	h := newHarness(host)
	g, err := newGuard(h.seams(), "", []Option{WithSafetyMargin(0)})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = g.Close() })

	return g
}

func BenchmarkAvailable(b *testing.B) {
	g := benchGuard(b, 1<<40)
	b.ReportAllocs()
	for b.Loop() {
		_ = g.Available()
	}
}

func BenchmarkCanAllocate(b *testing.B) {
	g := benchGuard(b, 1<<40)
	b.ReportAllocs()
	for b.Loop() {
		_ = g.CanAllocate(1 << 20)
	}
}

// BenchmarkTryReserveRelease runs b.N reservations, each released at once, spread over a fixed number of goroutines,
// so ns/op is the inverse of the total throughput.
// Admitted and rejected reservations are reported apart:
// released room comes back only on a sample, so a loop that mostly rejects must not pass for reservation throughput.
// The budget is large enough that no reservation of the run is rejected.
func BenchmarkTryReserveRelease(b *testing.B) {
	for _, workers := range []int{1, 4, 16, 64} {
		b.Run(fmt.Sprintf("goroutines=%d", workers), func(b *testing.B) {
			g := benchGuard(b, 1<<60)
			b.ReportAllocs()
			start := make(chan struct{})
			var wg sync.WaitGroup
			// b.Loop cannot be shared between goroutines, so the work is split by b.N.
			for i := range workers {
				n := b.N / workers
				if i < b.N%workers {
					n++
				}
				wg.Go(func() {
					<-start
					for range n {
						r, err := g.TryReserve(1)
						if err != nil {
							b.Error(err)

							return
						}
						r.Release()
					}
				})
			}
			b.ResetTimer()
			close(start)
			wg.Wait()
			b.StopTimer()
			b.ReportMetric(float64(b.N)-float64(g.Stats().Rejections), "admitted")
			b.ReportMetric(float64(g.Stats().Rejections), "rejected")
		})
	}
}

// BenchmarkTryReserveRejected measures a reservation that does not fit.
func BenchmarkTryReserveRejected(b *testing.B) {
	g := benchGuard(b, 1<<20)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = g.TryReserve(1 << 30)
	}
}
