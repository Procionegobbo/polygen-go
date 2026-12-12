package ocamlrand

import "testing"

// Expected values printed by OCaml 4.14:
//
//	Random.init seed; Random.int 1000 (five times)
func TestMatchesOCaml(t *testing.T) {
	cases := map[int64][]int{
		42:        {14, 655, 623, 953, 57},
		0:         {752, 190, 154, 936, 162},
		-7:        {343, 664, 25, 212, 153},
		123456789: {900, 777, 739, 731, 859},
	}
	for seed, want := range cases {
		r := New(seed)
		for i, w := range want {
			if got := r.Intn(1000); got != w {
				t.Errorf("seed %d, draw %d: got %d, want %d", seed, i, got, w)
			}
		}
	}
}
