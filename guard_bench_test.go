package oomori

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func benchGuard(b *testing.B, host uint64) *Guard {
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

func BenchmarkLevel(b *testing.B) {
	g := benchGuard(b, 1<<40)
	b.ReportAllocs()
	for b.Loop() {
		_ = g.Level()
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

// BenchmarkSampleLive takes samples of the machine that runs it, through the real readers, without the sampler goroutine.
// It skips where the guard has no support or the first sample fails.
func BenchmarkSampleLive(b *testing.B) {
	g, err := newGuard(platform(), "", nil)
	if err != nil {
		b.Skip(err)
	}
	b.Cleanup(func() { _ = g.Close() })
	if g.seams.host == nil {
		b.Skip("unsupported platform")
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := g.sample(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(g.last.terms.levels)), "levels")
}

// BenchmarkSampleLiveCold is BenchmarkSampleLive with 100 ms between two samples, untimed,
// as the sampler leaves them; caches and the kernel's per-processor counters are then as a real sample finds them.
func BenchmarkSampleLiveCold(b *testing.B) {
	g, err := newGuard(platform(), "", nil)
	if err != nil {
		b.Skip(err)
	}
	b.Cleanup(func() { _ = g.Close() })
	if g.seams.host == nil {
		b.Skip("unsupported platform")
	}
	for b.Loop() {
		b.StopTimer()
		time.Sleep(100 * time.Millisecond) // the interval between two samples, injected
		b.StartTimer()
		if err := g.sample(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLevelBesideReservations measures Level, which loads one value that only the sampler writes,
// while other goroutines reserve and release without a pause.
// It shows whether what those goroutines write shares a cache line with what Level reads.
func BenchmarkLevelBesideReservations(b *testing.B) {
	for _, writers := range []int{0, 1, 4, 16} {
		b.Run(fmt.Sprintf("writers=%d", writers), func(b *testing.B) {
			g := benchGuard(b, 1<<60)
			stop := make(chan struct{})
			var wg sync.WaitGroup
			for range writers {
				wg.Go(func() {
					for {
						select {
						case <-stop:
							return
						default:
						}
						for range 1000 {
							if r, err := g.TryReserve(1); err == nil {
								r.Release()
							}
						}
					}
				})
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = g.Level()
			}
			close(stop)
			wg.Wait()
		})
	}
}
