package polygen

// This file is the preprocessor (pre.ml in the original). It rewrites the
// parsed grammar into a simpler form (Absyn1) where:
//
//   - unfoldings (>X, >(...)) are inlined, so each alternative of the
//     unfolded production becomes an alternative of the enclosing one;
//   - mobile groups {...} are expanded into every permutation;
//   - locks (<X) become plain references.
//
// The order in which alternatives are produced matters: with a fixed seed
// the generator picks alternatives by index, so it must match the original
// exactly to reproduce its output.

type atom1 interface{ isAtom1() }

type termAtom1 struct{ t terminal }
type nonTermAtom1 struct{ p path }
type selAtom1 struct {
	inner    atom1
	label    string
	hasLabel bool
}
type subAtom1 struct {
	decls []*bind1
	prod  *prod1
}

func (*termAtom1) isAtom1()    {}
func (*nonTermAtom1) isAtom1() {}
func (*selAtom1) isAtom1()     {}
func (*subAtom1) isAtom1()     {}

// seq1 is an alternative. id indexes the per-generator usage counters used
// by the shuffling selector (the original stores a mutable int ref inside
// the tree; keeping counters outside makes the Grammar immutable and thus
// safe to share between goroutines).
type seq1 struct {
	label    string
	hasLabel bool
	atoms    []atom1
	id       int
}

type prod1 struct{ seqs []*seq1 }

type bind1 struct {
	mode bindMode
	sym  string
	prod *prod1
}

// mobAtom is an atom tagged as mobile (Former in the original) or fixed.
type mobAtom struct {
	mobile bool
	a      atom1
}

type preprocessor struct{ nseqs int }

func (pp *preprocessor) newSeq(label string, hasLabel bool, atoms []atom1) *seq1 {
	s := &seq1{label: label, hasLabel: hasLabel, atoms: atoms, id: pp.nseqs}
	pp.nseqs++
	return s
}

func preprocess(decls []*decl0) ([]*bind1, int) {
	pp := &preprocessor{}
	var e *env[*prod0]
	out := pp.decls(declareProds(e, decls), decls)
	return out, pp.nseqs
}

func (pp *preprocessor) decls(e *env[*prod0], decls []*decl0) []*bind1 {
	out := make([]*bind1, len(decls))
	for i, d := range decls {
		out[i] = &bind1{mode: d.mode, sym: d.sym, prod: pp.prod(e, d.prod)}
	}
	return out
}

func (pp *preprocessor) prod(e *env[*prod0], p *prod0) *prod1 {
	out := &prod1{}
	for _, s := range p.seqs {
		out.seqs = append(out.seqs, pp.seq(e, s)...)
	}
	return out
}

// seq expands one alternative into one or more: every combination of the
// expansions of its atoms becomes an alternative, and each of those is
// wrapped in a sub-production listing the permutations of its mobile atoms.
func (pp *preprocessor) seq(e *env[*prod0], s *seq0) []*seq1 {
	choices := make([][]mobAtom, len(s.atoms))
	for i, a := range s.atoms {
		choices[i] = pp.atom(e, a)
	}
	var out []*seq1
	for _, mseq := range comb(choices) {
		var perms []*seq1
		for _, atoms := range arrange(mseq) {
			perms = append(perms, pp.newSeq("", false, atoms))
		}
		sub := &subAtom1{prod: &prod1{seqs: perms}}
		out = append(out, pp.newSeq(s.label, s.hasLabel, []atom1{sub}))
	}
	return out
}

func (pp *preprocessor) atom(e *env[*prod0], a atom0) []mobAtom {
	switch a := a.(type) {
	case *termAtom0:
		return []mobAtom{{false, &termAtom1{a.t}}}

	case *selAtom0:
		inner := pp.atom(e, a.inner)
		out := make([]mobAtom, len(inner))
		for i, m := range inner {
			out[i] = mobAtom{m.mobile, &selAtom1{inner: m.a, label: a.label, hasLabel: a.hasLabel}}
		}
		return out

	case *foldAtom0:
		if a.mode != modeUnfold { // fold and lock behave the same here
			switch u := a.u.(type) {
			case *nonTerm0:
				return []mobAtom{{false, &nonTermAtom1{u.p}}}
			case *sub0:
				e2 := declareProds(e, u.decls)
				sub := &subAtom1{decls: pp.decls(e2, u.decls), prod: pp.prod(e2, u.prod)}
				return []mobAtom{{u.mobile, sub}}
			}
		}
		switch u := a.u.(type) {
		case *nonTerm0:
			// Inline the production bound to the symbol. As in the
			// original, it is preprocessed in the current scope.
			p, _ := e.lookup(u.p)
			var out []mobAtom
			for _, s := range pp.prod(e, p).seqs {
				out = append(out, mobAtom{false, &subAtom1{prod: &prod1{seqs: []*seq1{s}}}})
			}
			return out
		case *sub0:
			e2 := declareProds(e, u.decls)
			var out []mobAtom
			for _, s := range pp.prod(e2, u.prod).seqs {
				sub := &subAtom1{decls: pp.decls(e2, u.decls), prod: &prod1{seqs: []*seq1{s}}}
				out = append(out, mobAtom{u.mobile, sub})
			}
			return out
		}
	}
	panic("polygen: unexpected atom")
}

// comb returns the cartesian product of the lists, in lexicographic order.
func comb(ll [][]mobAtom) [][]mobAtom {
	if len(ll) == 0 {
		return nil
	}
	if len(ll) == 1 {
		out := make([][]mobAtom, len(ll[0]))
		for i, x := range ll[0] {
			out[i] = []mobAtom{x}
		}
		return out
	}
	rest := comb(ll[1:])
	var out [][]mobAtom
	for _, x := range ll[0] {
		for _, l := range rest {
			out = append(out, append([]mobAtom{x}, l...))
		}
	}
	return out
}

// permute lists the permutations of l in the same order as the original.
func permute(l []atom1) [][]atom1 {
	switch len(l) {
	case 0:
		return nil
	case 1:
		return [][]atom1{{l[0]}}
	}
	// expl walks l keeping the reversed prefix h, and emits the
	// permutations starting with each element, last element first.
	var expl func(l, h []atom1) [][]atom1
	expl = func(l, h []atom1) [][]atom1 {
		if len(l) == 0 {
			return nil
		}
		x, xs := l[0], l[1:]
		out := expl(xs, append([]atom1{x}, h...))
		rest := append(append([]atom1{}, h...), xs...)
		for _, p := range permute(rest) {
			out = append(out, append([]atom1{x}, p...))
		}
		return out
	}
	return expl(l, nil)
}

// arrange returns the sequence with its mobile atoms placed in every
// possible order, fixed atoms staying where they are.
func arrange(mseq []mobAtom) [][]atom1 {
	var mobiles []atom1
	for _, m := range mseq {
		if m.mobile {
			mobiles = append(mobiles, m.a)
		}
	}
	proj := func(order []atom1) []atom1 {
		out := make([]atom1, len(mseq))
		k := 0
		for i, m := range mseq {
			if m.mobile {
				out[i] = order[k]
				k++
			} else {
				out[i] = m.a
			}
		}
		return out
	}
	perms := permute(mobiles)
	if len(perms) == 0 {
		return [][]atom1{proj(nil)}
	}
	out := make([][]atom1, len(perms))
	for i, p := range perms {
		out[i] = proj(p)
	}
	return out
}
