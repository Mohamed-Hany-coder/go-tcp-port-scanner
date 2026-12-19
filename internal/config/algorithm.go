package config

import "strings"

// Algorithm selects how probes are scheduled during a scan.
type Algorithm string

const (
	// AlgorithmSequential probes one port at a time.
	AlgorithmSequential Algorithm = "sequential"
	// AlgorithmBatch starts a group of probes and waits for all of them.
	AlgorithmBatch Algorithm = "batch"
	// AlgorithmPool keeps a fixed number of workers busy from a shared queue.
	AlgorithmPool Algorithm = "pool"
	// AlgorithmAdaptive adjusts concurrency and timeout to the measured network.
	AlgorithmAdaptive Algorithm = "adaptive"
)

// Algorithms lists every supported algorithm from simplest to most advanced.
func Algorithms() []Algorithm {
	return []Algorithm{AlgorithmSequential, AlgorithmBatch, AlgorithmPool, AlgorithmAdaptive}
}

// PortOrder selects the order in which ports are probed. It affects when results
// appear, not the final report, which is always sorted by port.
type PortOrder string

const (
	// OrderAscending probes from the lowest port to the highest.
	OrderAscending PortOrder = "ascending"
	// OrderRandom probes in a uniformly random order.
	OrderRandom PortOrder = "random"
	// OrderCommon probes well-known service ports first.
	OrderCommon PortOrder = "common"
)

// PortOrders lists every supported port order.
func PortOrders() []PortOrder {
	return []PortOrder{OrderAscending, OrderRandom, OrderCommon}
}

// JoinNames formats option names for help and error messages.
func JoinNames[T ~string](options []T) string {
	names := make([]string, len(options))
	for i, option := range options {
		names[i] = string(option)
	}
	return strings.Join(names, ", ")
}
