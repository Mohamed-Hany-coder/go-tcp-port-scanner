package scanner

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// strategy is one scheduling algorithm. It decides when each port is probed. It
// must stop starting probes once r.ctx is done and must return only after every
// probe it started has finished.
type strategy func(r *run)

// strategyFor returns the implementation of a validated algorithm name.
func strategyFor(algorithm config.Algorithm) strategy {
	switch algorithm {
	case config.AlgorithmSequential:
		return runSequential
	case config.AlgorithmBatch:
		return runBatch
	case config.AlgorithmAdaptive:
		return runAdaptive
	default:
		return runPool
	}
}

// timeoutFunc returns the time allowed for the given attempt, counted from 1.
type timeoutFunc func(attempt int) time.Duration

// run is the state shared between a strategy and the Scanner for one scan.
type run struct {
	ctx     context.Context
	ports   []int // in probing order
	workers int   // the most probes that may run at once
	timeout time.Duration

	probePort func(port int, timeoutFor timeoutFunc) (results.PortResult, error)
	resultsCh chan<- results.PortResult

	active      atomic.Int64 // probes running now
	peak        atomic.Int64 // highest value active has reached
	limit       atomic.Int64 // probes the strategy currently allows at once
	waitPerPort atomic.Int64 // current first-attempt timeout in nanoseconds
}

// probe probes one port and publishes the result.
func (r *run) probe(port int, timeoutFor timeoutFunc) {
	res, _ := r.measure(port, timeoutFor)
	r.resultsCh <- res
}

// measure probes one port without publishing the result. The strategy must
// publish a result for every port it measures. Publishing a port again replaces
// its earlier result.
func (r *run) measure(port int, timeoutFor timeoutFunc) (results.PortResult, error) {
	active := r.active.Add(1)
	for peak := r.peak.Load(); active > peak && !r.peak.CompareAndSwap(peak, active); {
		peak = r.peak.Load()
	}
	res, err := r.probePort(port, timeoutFor)
	r.active.Add(-1)
	return res, err
}

// fixedTimeout allows the configured timeout for every attempt.
func (r *run) fixedTimeout(int) time.Duration { return r.timeout }

// runSequential probes one port at a time. It is the baseline: the total time is
// the sum of all probe times.
func runSequential(r *run) {
	r.limit.Store(1)
	for _, port := range r.ports {
		if r.ctx.Err() != nil {
			return
		}
		r.probe(port, r.fixedTimeout)
	}
}

// runBatch starts up to r.workers probes, waits for all of them, and repeats.
// One slow port therefore holds up its whole batch.
func runBatch(r *run) {
	r.limit.Store(int64(r.workers))
	for start := 0; start < len(r.ports) && r.ctx.Err() == nil; start += r.workers {
		batch := r.ports[start:min(start+r.workers, len(r.ports))]
		var wg sync.WaitGroup
		for _, port := range batch {
			wg.Go(func() { r.probe(port, r.fixedTimeout) })
		}
		wg.Wait()
	}
}

// runPool keeps r.workers goroutines busy from a shared queue, so a slow port
// occupies one worker while the others continue.
func runPool(r *run) {
	r.limit.Store(int64(r.workers))
	jobs := make(chan int)

	var wg sync.WaitGroup
	for range r.workers {
		wg.Go(func() {
			for port := range jobs {
				r.probe(port, r.fixedTimeout)
			}
		})
	}

feed:
	for _, port := range r.ports {
		select {
		case jobs <- port:
		case <-r.ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
}
