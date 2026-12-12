// Package polygen is a Go port of Polygen, the random sentence generator
// by Alvise Spanò (https://github.com/alvisespano/Polygen).
//
// A grammar written in the Polygen Meta Language is compiled once into a
// Grammar, then any number of Generators can produce sentences from it:
//
//	g, err := polygen.ParseFile("eng/paper.grm")
//	if err != nil { ... }
//	text, err := g.NewGenerator().Generate("S")
//
// A Grammar is immutable and can be shared between goroutines. A Generator
// holds a random source and some selection state, so use one per goroutine.
package polygen

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"

	"github.com/Procionegobbo/polygen-go/internal/ocamlrand"
)

// DefaultStart is the conventional start symbol of a grammar.
const DefaultStart = "S"

// Grammar is a parsed, checked and preprocessed grammar.
type Grammar struct {
	decls    []*bind1
	nseqs    int
	warnings []Warning
}

// Parse compiles a grammar from source. name is used in error messages,
// typically the file name.
//
// Syntax errors and semantic errors (undefined symbols, cyclic unfoldings)
// are returned as *Error. Non fatal diagnostics are available through
// Grammar.Warnings or, when compilation fails, Error.Warnings.
func Parse(name string, src []byte) (*Grammar, error) {
	decls, li, err := parse(name, src)
	if err != nil {
		return nil, err
	}
	g := &Grammar{}
	if !hasDecl(decls, "I") {
		g.warnings = append(g.warnings, Warning{Level: 1, Msg: "undefined symbol 'I': option -info won't work"})
	}
	ws, err := check(li, decls)
	g.warnings = append(g.warnings, ws...)
	if err != nil {
		err.(*Error).Warnings = g.warnings
		return nil, err
	}
	g.decls, g.nseqs = preprocess(decls)
	return g, nil
}

// ParseFile reads and compiles a grammar file.
func ParseFile(filename string) (*Grammar, error) {
	src, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return Parse(filename, src)
}

// MustParse is like Parse but panics on error. It is meant for grammars
// embedded in programs, typically initialised in a package level var.
func MustParse(name, src string) *Grammar {
	g, err := Parse(name, []byte(src))
	if err != nil {
		panic(err)
	}
	return g
}

func hasDecl(decls []*decl0, sym string) bool {
	for _, d := range decls {
		if d.sym == sym {
			return true
		}
	}
	return false
}

// Warnings returns the diagnostics found while compiling the grammar.
func (g *Grammar) Warnings() []Warning { return g.warnings }

// Symbols returns the non-terminal symbols defined at top level, in order.
func (g *Grammar) Symbols() []string {
	out := make([]string, len(g.decls))
	for i, d := range g.decls {
		out[i] = d.sym
	}
	return out
}

// Has reports whether sym is defined at top level.
func (g *Grammar) Has(sym string) bool {
	for _, d := range g.decls {
		if d.sym == sym {
			return true
		}
	}
	return false
}

// Preprocessed returns the preprocessed grammar in the textual form printed
// by the original "polygen -pre".
func (g *Grammar) Preprocessed() string { return prettyDecls("", g.decls) }

// Source is a source of random numbers. *math/rand.Rand satisfies it.
type Source interface {
	// Intn returns a non-negative pseudo-random number in [0, n).
	Intn(n int) int
}

// Generator produces sentences from a Grammar. It is not safe for
// concurrent use.
type Generator struct {
	g        *Grammar
	rng      Source
	shuffle  bool
	counters []int
	maxDepth int
	labels   []string
	seed     int64
}

// Option configures a Generator.
type Option func(*Generator)

// WithSeed makes generation deterministic and compatible with the original:
// the same grammar and seed produce the same text as "polygen -seed N".
// As in the original, giving a seed also disables shuffling.
func WithSeed(seed int64) Option {
	return func(gen *Generator) {
		gen.rng = ocamlrand.New(seed)
		gen.seed = seed
		gen.shuffle = false
	}
}

// WithSource uses a custom random source. Shuffling stays as configured.
func WithSource(src Source) Option {
	return func(gen *Generator) { gen.rng = src }
}

// WithShuffle enables or disables shuffling, the selection strategy that
// favours alternatives used less often. It is on by default.
func WithShuffle(on bool) Option {
	return func(gen *Generator) { gen.shuffle = on }
}

// WithLabels sets the labels active when generation starts (option -l).
func WithLabels(labels ...string) Option {
	return func(gen *Generator) { gen.labels = append(gen.labels, labels...) }
}

// WithMaxDepth limits the nesting of expansions (default 50000), so that
// runaway recursive grammars fail with ErrTooDeep instead of exhausting
// the stack.
func WithMaxDepth(n int) Option {
	return func(gen *Generator) { gen.maxDepth = n }
}

// NewGenerator returns a Generator for the grammar. Without options it
// behaves like the original run without -seed: random seed and shuffling.
func (g *Grammar) NewGenerator(opts ...Option) *Generator {
	gen := &Generator{g: g, shuffle: true, maxDepth: 50000, counters: make([]int, g.nseqs)}
	for _, o := range opts {
		o(gen)
	}
	if gen.rng == nil {
		var b [8]byte
		_, _ = rand.Read(b[:])
		gen.seed = int64(binary.LittleEndian.Uint64(b[:]) & 0x3FFFFFFF)
		gen.rng = ocamlrand.New(gen.seed)
	}
	return gen
}

// Seed returns the seed in use, when the generator uses the built-in
// source (it is random unless WithSeed was given).
func (gen *Generator) Seed() int64 { return gen.seed }

// Generate produces one sentence starting from the given symbol. Calling
// it again continues the same random sequence, like "polygen -X N".
func (gen *Generator) Generate(start string) (text string, err error) {
	if !gen.g.Has(start) {
		return "", &Error{Msg: fmt.Sprintf("undefined start symbol '%s'", start)}
	}
	st := &genState{g: gen}
	defer func() {
		if r := recover(); r != nil {
			b, ok := r.(bail)
			if !ok {
				panic(r)
			}
			if b.err == nil {
				err = ErrTooDeep
			} else {
				err = b.err
			}
		}
	}()
	top := newScope(nil, gen.g.decls, newLabelSet(gen.labels))
	st.atom(top, top.lbs, &nonTermAtom1{path{sym: start}})
	return render(st.out), nil
}

// Generate is a convenience function: it compiles src and produces one
// sentence from the default start symbol with a random seed.
func Generate(src string) (string, error) {
	g, err := Parse("grammar", []byte(src))
	if err != nil {
		return "", err
	}
	return g.NewGenerator().Generate(DefaultStart)
}
