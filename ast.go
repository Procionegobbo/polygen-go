package polygen

// This file defines the abstract syntax produced by the parser, the Go
// counterpart of Absyn0 in the original absyn.ml.
//
// OCaml models it with variant types; the idiomatic Go equivalent of a
// closed sum type is a small interface implemented by a fixed set of
// structs, consumed with a type switch. The unexported marker method keeps
// other packages from adding cases.

type termKind int

const (
	termEpsilon    termKind = iota // _
	termConcat                     // ^
	termCapitalize                 // \
	termWord                       // a word or a quoted string
)

type terminal struct {
	kind termKind
	word string // only for termWord
}

// path names a non-terminal, optionally qualified by import namespaces
// (A/B/Sym). Qualified paths are parsed but, as in the original, imports
// are not supported by the later phases.
type path struct {
	prefix []string
	sym    string
}

func (p path) String() string {
	s := ""
	for _, q := range p.prefix {
		s += q + "/"
	}
	return s + p.sym
}

// ---- atoms ----

type atom0 interface {
	span() span
	isAtom0()
}

type termAtom0 struct {
	t   terminal
	loc span
}

type foldMode int

const (
	modeFold   foldMode = iota // X or (...)
	modeUnfold                 // >X or >(...)
	modeLock                   // <X or <(...)
)

// foldAtom0 is a reference to an unfoldable thing (a non-terminal or a
// sub-production) together with how it has to be expanded.
type foldAtom0 struct {
	mode foldMode
	u    unfoldable0
	loc  span
}

// selAtom0 is label selection: a.label, or a. (which resets labels).
type selAtom0 struct {
	inner    atom0
	label    string
	hasLabel bool
	loc      span
}

func (a *termAtom0) span() span { return a.loc }
func (a *foldAtom0) span() span { return a.loc }
func (a *selAtom0) span() span  { return a.loc }
func (*termAtom0) isAtom0()     {}
func (*foldAtom0) isAtom0()     {}
func (*selAtom0) isAtom0()      {}

// ---- unfoldables ----

type unfoldable0 interface{ isUnfoldable0() }

type nonTerm0 struct{ p path }

// sub0 is a parenthesised sub-production with optional local declarations.
// mobile marks {...}, whose atoms are permuted.
type sub0 struct {
	mobile bool
	decls  []*decl0
	prod   *prod0
}

func (*nonTerm0) isUnfoldable0() {}
func (*sub0) isUnfoldable0()     {}

// ---- sequences, productions, declarations ----

type seq0 struct {
	label    string
	hasLabel bool
	atoms    []atom0
	loc      span
}

type prod0 struct {
	seqs []*seq0
	loc  span
}

type bindMode int

const (
	bindDef    bindMode = iota // ::=
	bindAssign                 // :=
)

type decl0 struct {
	mode bindMode
	sym  string
	prod *prod0
	loc  span
}
