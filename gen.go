package polygen

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// labelSet is an immutable sorted set of active labels. Labels are few, so
// a sorted slice is simpler and faster than a map, and immutability lets
// every recursive call share its parent's set safely.
type labelSet []string

func (s labelSet) has(lb string) bool {
	i := sort.SearchStrings(s, lb)
	return i < len(s) && s[i] == lb
}

func (s labelSet) add(lb string) labelSet {
	i := sort.SearchStrings(s, lb)
	if i < len(s) && s[i] == lb {
		return s
	}
	out := make(labelSet, 0, len(s)+1)
	out = append(out, s[:i]...)
	out = append(out, lb)
	return append(out, s[i:]...)
}

func newLabelSet(lbs []string) labelSet {
	var s labelSet
	for _, lb := range lbs {
		s = s.add(lb)
	}
	return s
}

// scope is the runtime environment of a list of declarations. Assignments
// (:=) are evaluated at most once per scope instance, the first time they
// are used, with the labels active when the scope was entered.
type scope struct {
	parent *scope
	binds  []*bind1
	lbs    labelSet
	memo   [][]terminal
	done   []bool
}

func newScope(parent *scope, binds []*bind1, lbs labelSet) *scope {
	return &scope{parent: parent, binds: binds, lbs: lbs,
		memo: make([][]terminal, len(binds)), done: make([]bool, len(binds))}
}

func (s *scope) lookup(p path) (*scope, int) {
	if len(p.prefix) == 0 {
		for sc := s; sc != nil; sc = sc.parent {
			for i, b := range sc.binds {
				if b.sym == p.sym {
					return sc, i
				}
			}
		}
	}
	return nil, -1
}

// ErrTooDeep is returned when generation exceeds the maximum recursion
// depth, which happens with grammars that (almost) never terminate.
var ErrTooDeep = errors.New("polygen: maximum recursion depth exceeded")

type genState struct {
	g     *Generator
	depth int
	out   []terminal
}

func (st *genState) enter() {
	st.depth++
	if st.depth > st.g.maxDepth {
		panic(bail{}) // turned into ErrTooDeep by Generate
	}
}

func (st *genState) atom(sc *scope, lbs labelSet, a atom1) {
	switch a := a.(type) {
	case *termAtom1:
		st.out = append(st.out, a.t)
	case *nonTermAtom1:
		st.enter()
		dsc, i := sc.lookup(a.p)
		if dsc == nil {
			// cannot happen for checked grammars
			panic(bail{&Error{Msg: fmt.Sprintf("undefined non-terminal symbol '%s'", a.p)}})
		}
		b := dsc.binds[i]
		if b.mode == bindDef {
			st.prod(dsc, lbs, b.prod)
		} else {
			if !dsc.done[i] {
				saved := st.out
				st.out = nil
				st.prod(dsc, dsc.lbs, b.prod)
				dsc.memo[i], dsc.done[i] = st.out, true
				st.out = saved
			}
			st.out = append(st.out, dsc.memo[i]...)
		}
		st.depth--
	case *selAtom1:
		if a.hasLabel {
			st.atom(sc, lbs.add(a.label), a.inner)
		} else {
			st.atom(sc, nil, a.inner)
		}
	case *subAtom1:
		st.enter()
		inner := sc
		if len(a.decls) > 0 {
			inner = newScope(sc, a.decls, lbs)
		}
		st.prod(inner, lbs, a.prod)
		st.depth--
	}
}

func (st *genState) prod(sc *scope, lbs labelSet, p *prod1) {
	seqs := p.seqs
	if len(lbs) > 0 {
		seqs = nil
		for _, s := range p.seqs {
			if !s.hasLabel || lbs.has(s.label) {
				seqs = append(seqs, s)
			}
		}
	}
	if len(seqs) == 0 {
		st.out = append(st.out, terminal{kind: termEpsilon})
		return
	}
	s := st.g.selectSeq(seqs)
	for _, a := range s.atoms {
		st.atom(sc, lbs, a)
	}
}

// selectSeq picks an alternative. Without shuffling it is a plain uniform
// choice. With shuffling (the default of the original when no seed is
// given) alternatives that were picked less often are favoured, which
// makes repeated generations more varied.
func (g *Generator) selectSeq(seqs []*seq1) *seq1 {
	if !g.shuffle {
		return seqs[g.rng.Intn(len(seqs))]
	}
	sorted := append([]*seq1(nil), seqs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return g.counters[sorted[i].id] < g.counters[sorted[j].id]
	})
	max := g.counters[sorted[len(sorted)-1].id]
	n := 0
	for _, s := range sorted {
		n += max - g.counters[s.id] + 1
	}
	k := g.rng.Intn(n + 1)
	chosen := sorted[len(sorted)-1]
	for _, s := range sorted[:len(sorted)-1] {
		k -= max - g.counters[s.id] + 1
		if k <= 0 {
			chosen = s
			break
		}
	}
	g.counters[chosen.id]++
	return chosen
}

// render joins the terminals into the final text: words are separated by
// spaces, ^ glues two words together and \ capitalizes the next word.
func render(terms []terminal) string {
	var b strings.Builder
	capNext := false
	spc := ""
	for _, t := range terms {
		switch t.kind {
		case termConcat:
			spc = ""
		case termCapitalize:
			capNext = true
		case termWord:
			b.WriteString(spc)
			w := t.word
			if capNext {
				w = capitalize(w)
			}
			b.WriteString(w)
			capNext, spc = false, " "
		}
	}
	return b.String()
}

// capitalize uppercases the first letter of w. ASCII words behave exactly
// like OCaml's String.capitalize_ascii; as an extension, a word starting
// with a valid UTF-8 letter (e.g. "è") is capitalized too. Other bytes,
// like Latin-1 produced by \ddd escapes, are left alone as in the original.
func capitalize(w string) string {
	if w == "" {
		return w
	}
	if c := w[0]; c < utf8.RuneSelf {
		if c >= 'a' && c <= 'z' {
			return string(c-'a'+'A') + w[1:]
		}
		return w
	}
	r, size := utf8.DecodeRuneInString(w)
	if r == utf8.RuneError {
		return w
	}
	return string(unicode.ToUpper(r)) + w[size:]
}
