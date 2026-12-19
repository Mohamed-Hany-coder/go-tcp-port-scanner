package ports

import (
	"math/rand/v2"
	"slices"
)

// Shuffled returns a copy of list in uniformly random order, using the
// Fisher-Yates algorithm. A nil rng uses the global random source.
func Shuffled(list []int, rng *rand.Rand) []int {
	intN := rand.IntN
	if rng != nil {
		intN = rng.IntN
	}
	shuffled := slices.Clone(list)
	for i := len(shuffled) - 1; i > 0; i-- {
		j := intN(i + 1)
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}
	return shuffled
}

// CommonFirst returns a copy of list with well-known service ports moved to the
// front, most common first. The remaining ports keep their order.
func CommonFirst(list []int) []int {
	common := Common()
	rank := make(map[int]int, len(common))
	for i, port := range common {
		rank[port] = i
	}
	rankOf := func(port int) int {
		if r, ok := rank[port]; ok {
			return r
		}
		return len(common)
	}
	ordered := slices.Clone(list)
	slices.SortStableFunc(ordered, func(a, b int) int { return rankOf(a) - rankOf(b) })
	return ordered
}
