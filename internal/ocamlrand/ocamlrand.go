// Package ocamlrand is a bit-exact reimplementation of the pseudo random
// number generator of the OCaml standard library (module Random, OCaml 4.x).
//
// The original Polygen is written in OCaml and, when invoked with -seed N,
// draws every choice from Random.int. Reproducing the very same generator
// lets this port print exactly the same sentences as the original for the
// same grammar and the same seed.
//
// The algorithm is a lagged Fibonacci generator F(55, 24, +) whose state is
// initialised by hashing the seed with MD5 (see stdlib/random.ml).
package ocamlrand

import (
	"crypto/md5"
	"strconv"
)

const mask30 = 0x3FFFFFFF

// Rand is the state of an OCaml compatible generator. It is not safe for
// concurrent use.
type Rand struct {
	st  [55]int64
	idx int
}

// New returns a generator initialised like OCaml's Random.init seed.
func New(seed int64) *Rand {
	r := &Rand{}
	r.fullInit([]int64{seed})
	return r
}

func (r *Rand) fullInit(seed []int64) {
	if len(seed) == 0 {
		seed = []int64{0}
	}
	l := len(seed)
	for i := 0; i < 55; i++ {
		r.st[i] = int64(i)
	}
	accu := []byte("x")
	n := 55
	if l > n {
		n = l
	}
	for i := 0; i <= 54+n; i++ {
		j := i % 55
		k := i % l
		// combine accu x = Digest.string (accu ^ string_of_int x)
		sum := md5.Sum(append(append([]byte{}, accu...), strconv.FormatInt(seed[k], 10)...))
		accu = sum[:]
		extract := int64(accu[0]) | int64(accu[1])<<8 | int64(accu[2])<<16 | int64(accu[3])<<24
		r.st[j] = (r.st[j] ^ extract) & mask30
	}
	r.idx = 0
}

// Bits returns 30 random bits, like Random.bits.
func (r *Rand) Bits() int64 {
	r.idx = (r.idx + 1) % 55
	cur := r.st[r.idx]
	nv := r.st[(r.idx+24)%55] + (cur ^ ((cur >> 25) & 0x1F))
	nv &= mask30
	r.st[r.idx] = nv
	return nv
}

// Intn returns a uniform integer in [0, n), like Random.int n.
// It panics if n <= 0 or n > 2^30-1, as OCaml does.
func (r *Rand) Intn(n int) int {
	if n <= 0 || n > mask30 {
		panic("ocamlrand: Intn argument out of range")
	}
	bound := int64(n)
	for {
		b := r.Bits()
		v := b % bound
		if b-v <= mask30-bound+1 {
			return int(v)
		}
	}
}
