package scanner

import (
	"slices"
	"sync"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

const (
	// initialWindow is how many probes the adaptive algorithm starts with.
	initialWindow = 10
	// minAdaptiveTimeout keeps small delays from being mistaken for lost packets.
	minAdaptiveTimeout = 100 * time.Millisecond
)

// runAdaptive borrows two ideas from TCP. The number of simultaneous probes
// follows AIMD congestion control (see window), and the timeout follows the
// measured round-trip time (see rttEstimator).
//
// A timeout can mean a firewall or a lost packet. These look the same while the
// scan is busy, because an overloaded target may drop every retry too. So after
// the last port, a small sample of the ports that timed out is checked again at
// a gentle pace. If loss is proven by then, all of them are checked again, and
// each recheck publishes a new result for its port.
func runAdaptive(r *run) {
	type outcome struct {
		sequence int
		result   results.PortResult
		err      error
	}

	win := newWindow(r.workers)
	rtt := newRTTEstimator(r.timeout)
	done := make(chan outcome, r.workers)
	queue := slices.Clone(r.ports)
	doubtful := map[int]int{} // attempts already spent on ports without an answer
	lossProven, sampled, finished := false, false, false
	next, inFlight := 0, 0

	for {
		r.limit.Store(int64(win.size()))
		r.waitPerPort.Store(int64(rtt.timeout(1)))

		for inFlight < win.size() && next < len(queue) && r.ctx.Err() == nil {
			sequence, port := next, queue[next]
			next++
			inFlight++
			go func() {
				res, err := r.measure(port, rtt.timeout)
				done <- outcome{sequence, res, err}
			}()
		}
		if inFlight == 0 {
			if finished || len(doubtful) == 0 || r.ctx.Err() != nil || (sampled && !lossProven) {
				return
			}
			recheck := slices.DeleteFunc(slices.Clone(r.ports), func(port int) bool {
				_, ok := doubtful[port]
				return !ok
			})
			if lossProven {
				finished = true
			} else {
				sampled = true
				recheck = spread(recheck, initialWindow)
			}
			queue = append(queue, recheck...)
			win.restart()
			continue
		}

		o := <-done
		inFlight--
		res := o.result

		previous, isRecheck := doubtful[res.Port]
		answered := res.Status == results.StatusOpen || res.Status == results.StatusClosed
		if answered {
			rtt.observe(res.Latency)
		}
		// An answer from a port that was silent before proves a packet was lost.
		if isResourceLimit(o.err) || (answered && (res.Attempts > 1 || isRecheck)) {
			lossProven = true
		}
		switch {
		case res.Status == results.StatusCanceled:
			// The scan is stopping; this says nothing about the network.
		case answered && res.Attempts > 1, isResourceLimit(o.err):
			win.decrease(o.sequence, next)
		default:
			// A port that never answers is most likely filtered by a firewall.
			// Treating that as congestion would slow the scan for no benefit.
			win.increase()
		}

		switch {
		case isRecheck && res.Status == results.StatusCanceled:
			continue // The result published earlier still stands.
		case isRecheck:
			delete(doubtful, res.Port)
			res.Attempts += previous
		case res.Status == results.StatusTimeout || isResourceLimit(o.err):
			doubtful[res.Port] = res.Attempts
		}
		r.resultsCh <- res
	}
}

// window limits simultaneous probes using AIMD: additive increase while things
// go well, multiplicative decrease (halving) on congestion. Like TCP, it starts
// with a faster "slow start" phase that doubles the size every round.
type window struct {
	current   float64
	threshold float64 // slow start ends at this size
	limit     float64
	recovery  int // probes numbered below this predate the last decrease
}

func newWindow(limit int) *window {
	return &window{
		current:   float64(min(initialWindow, limit)),
		threshold: float64(limit),
		limit:     float64(limit),
	}
}

func (w *window) size() int { return int(w.current) }

// restart returns to at most the initial size and skips slow start, for a phase
// that should put little load on the target.
func (w *window) restart() {
	w.current = min(w.current, float64(initialWindow))
	w.threshold = w.current
}

func (w *window) increase() {
	if w.current < w.threshold {
		w.current++ // slow start
	} else {
		w.current += 1 / w.current // about one extra probe per round
	}
	w.current = min(w.current, w.limit)
}

// decrease halves the window because the probe numbered sequence met congestion.
// Probes started before the previous decrease are ignored, so one burst of
// losses halves the window only once. next is the number of the next new probe.
func (w *window) decrease(sequence, next int) {
	if sequence < w.recovery {
		return
	}
	w.recovery = next
	w.current = max(w.current/2, 1)
	w.threshold = w.current
}

// spread returns up to count evenly spaced elements of list.
func spread(list []int, count int) []int {
	if len(list) <= count {
		return list
	}
	picked := make([]int, count)
	for i := range picked {
		picked[i] = list[i*len(list)/count]
	}
	return picked
}

// rttEstimator derives a timeout from measured round-trip times with the
// Jacobson/Karels formula used by TCP: SRTT + 4*RTTVAR. It is safe for
// concurrent use.
type rttEstimator struct {
	mu       sync.Mutex
	smoothed time.Duration // SRTT
	variance time.Duration // RTTVAR
	measured bool
	min, max time.Duration
}

// newRTTEstimator returns an estimator that never exceeds limit and uses limit
// itself until the first measurement arrives.
func newRTTEstimator(limit time.Duration) *rttEstimator {
	return &rttEstimator{min: min(minAdaptiveTimeout, limit), max: limit}
}

func (e *rttEstimator) observe(sample time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.measured {
		e.measured = true
		e.smoothed = sample
		e.variance = sample / 2
		return
	}
	e.variance += ((e.smoothed - sample).Abs() - e.variance) / 4
	e.smoothed += (sample - e.smoothed) / 8
}

// timeout returns the time allowed for an attempt. It doubles on every retry.
func (e *rttEstimator) timeout(attempt int) time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.measured {
		return e.max
	}
	wait := max(e.smoothed+4*e.variance, e.min)
	for range attempt - 1 {
		if wait >= e.max {
			break
		}
		wait *= 2
	}
	return min(wait, e.max)
}
