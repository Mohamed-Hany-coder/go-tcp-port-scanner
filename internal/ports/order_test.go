package ports

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestShuffledIsUniformPermutation(t *testing.T) {
	list := []int{1, 2, 3}
	rng := rand.New(rand.NewPCG(1, 2))
	counts := map[[3]int]int{}
	const rounds = 6000
	for range rounds {
		got := Shuffled(list, rng)
		counts[[3]int(got)]++
	}
	if !slices.Equal(list, []int{1, 2, 3}) {
		t.Fatalf("input was modified: %v", list)
	}
	if len(counts) != 6 {
		t.Fatalf("saw %d permutations, want all 6", len(counts))
	}
	for permutation, n := range counts {
		if n < 850 || n > 1150 { // expected 1000
			t.Errorf("permutation %v appeared %d times, want about 1000", permutation, n)
		}
	}
	if got := Shuffled(list, nil); len(got) != 3 {
		t.Fatalf("Shuffled with nil rng = %v", got)
	}
}

func TestCommonFirst(t *testing.T) {
	list := []int{1, 2, 22, 80, 81, 443}
	if got, want := CommonFirst(list), []int{80, 443, 22, 1, 2, 81}; !slices.Equal(got, want) {
		t.Fatalf("CommonFirst = %v, want %v", got, want)
	}
	if list[0] != 1 || list[3] != 80 {
		t.Fatalf("input was modified: %v", list)
	}
}

func TestCommonPortsAreValidAndUnique(t *testing.T) {
	seen := map[int]bool{}
	for _, port := range commonPorts {
		if port < MinPort || port > MaxPort || seen[port] {
			t.Errorf("common port %d is invalid or repeated", port)
		}
		seen[port] = true
	}
}
