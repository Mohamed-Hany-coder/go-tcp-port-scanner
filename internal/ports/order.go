package ports

import (
	"math/rand/v2"
	"slices"
)

// commonPorts lists frequently used TCP service ports, most common first.
var commonPorts = []int{
	80, 443, 22, 21, 25, 3389, 110, 445, 139, 143, 53, 135, 3306, 8080, 1723,
	111, 995, 993, 5900, 587, 23, 8443, 8000, 8888, 5432, 1433, 6379, 27017,
	1521, 389, 636, 465, 514, 515, 548, 554, 631, 873, 902, 990, 1080, 1883,
	2049, 2375, 3000, 3128, 5000, 5060, 5357, 5672, 5985, 6443, 8008, 8081,
	8086, 9000, 9090, 9092, 9100, 9200, 10000, 11211, 32400, 49152,
}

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
	rank := make(map[int]int, len(commonPorts))
	for i, port := range commonPorts {
		rank[port] = i
	}
	rankOf := func(port int) int {
		if r, ok := rank[port]; ok {
			return r
		}
		return len(commonPorts)
	}
	ordered := slices.Clone(list)
	slices.SortStableFunc(ordered, func(a, b int) int { return rankOf(a) - rankOf(b) })
	return ordered
}
