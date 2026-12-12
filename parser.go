package polygen

import "fmt"

// parser is a hand written recursive descent parser for the grammar in the
// original parser.mly. Syntactic sugar ([...], (...)+, .(a|b), positional
// atoms, >>...<<) is desugared here exactly as the yacc actions do, so the
// rest of the pipeline only sees the core constructs.
type parser struct {
	toks []token
	pos  int
	li   *lineIndex
}

// reservedSym is the name of the helper non-terminal introduced by the
// desugaring. It starts with '_' so it can never clash with a user symbol.
const reservedSym = "__R"

func parse(file string, src []byte) (decls []*decl0, li *lineIndex, err error) {
	toks, lines := lex(src)
	p := &parser{toks: toks, li: newLineIndex(file, lines)}
	defer func() {
		if r := recover(); r != nil {
			b, ok := r.(bail)
			if !ok {
				panic(r)
			}
			li, err = p.li, b.err
		}
	}()
	return p.source(), p.li, nil
}

func (p *parser) peek() token { return p.toks[p.pos] }
func (p *parser) peekN(n int) token {
	if p.pos+n < len(p.toks) {
		return p.toks[p.pos+n]
	}
	return p.toks[len(p.toks)-1]
}
func (p *parser) advance() token {
	t := p.toks[p.pos]
	if t.kind != tEOF && t.kind != tIllegal {
		p.pos++
	}
	return t
}

func (p *parser) errorAt(s span, msg string) {
	panic(bail{&Error{Loc: p.li.loc(s), Msg: msg}})
}

// unexpected reports the current token as a syntax error, with the same
// wording as the original.
func (p *parser) unexpected() {
	t := p.peek()
	s := span{t.lexStart, t.lexEnd}
	switch {
	case t.kind == tIllegal:
		p.errorAt(s, t.err)
	case t.lexeme == "":
		p.errorAt(s, "unexpected empty token")
	default:
		p.errorAt(s, fmt.Sprintf("unexpected token \"%s\"", ocamlEscape(t.lexeme)))
	}
}

func (p *parser) expect(k tokKind) token {
	if p.peek().kind != k {
		p.unexpected()
	}
	return p.advance()
}

// source: (decl ';')+ EOF
func (p *parser) source() []*decl0 {
	var decls []*decl0
	for {
		decls = append(decls, p.decl())
		p.expect(tEOL)
		if p.peek().kind == tEOF {
			return decls
		}
	}
}

// decl: NONTERM ('::=' | ':=') prod | import QUOTE as NONTERM
func (p *parser) decl() *decl0 {
	t := p.peek()
	switch t.kind {
	case tNonTerm:
		p.advance()
		var mode bindMode
		switch p.peek().kind {
		case tDef:
			mode = bindDef
		case tAssign:
			mode = bindAssign
		default:
			p.unexpected()
		}
		p.advance()
		pr := p.prod()
		return &decl0{mode: mode, sym: t.text, prod: pr, loc: join(span{t.start, t.end}, pr.loc)}
	case tImport:
		p.importDecl()
	default:
		p.unexpected()
	}
	return nil
}

// importDecl parses an import directive and rejects it: the original
// parses imports too, but none of its later phases supports them.
func (p *parser) importDecl() {
	t := p.advance()
	p.expect(tQuote)
	p.expect(tAs)
	end := p.expect(tNonTerm)
	p.errorAt(span{t.start, end.end}, "import directives are not supported")
}

// prod: modif_seq ('|' modif_seq)*, then the +/- weights are expanded.
func (p *parser) prod() *prod0 {
	type weighted struct {
		w int
		s *seq0
	}
	var ws []weighted
	for {
		w := p.modif()
		ws = append(ws, weighted{w, p.seq()})
		if p.peek().kind != tPipe {
			break
		}
		p.advance()
	}
	weights := make([]int, len(ws))
	for i, x := range ws {
		weights[i] = x.w
	}
	var seqs []*seq0
	for i, n := range expand(weights) {
		for j := 0; j < n; j++ {
			seqs = append(seqs, ws[i].s)
		}
	}
	return &prod0{seqs: seqs, loc: join(ws[0].s.loc, ws[len(ws)-1].s.loc)}
}

// modif: a run of '+' and '-', each worth +1 or -1.
func (p *parser) modif() int {
	n := 0
	for {
		switch p.peek().kind {
		case tPlus:
			n++
		case tMinus:
			n--
		default:
			return n
		}
		p.advance()
	}
}

// expand turns weights into repetition counts: the lowest weight k counts
// once and every other item with weight n is repeated n-k+1 times. This is
// how Polygen implements "+" (more likely) and "-" (less likely).
func expand(weights []int) []int {
	k := weights[0]
	for _, w := range weights {
		if w < k {
			k = w
		}
	}
	out := make([]int, len(weights))
	for i, w := range weights {
		out[i] = w - k + 1
	}
	return out
}

func isLabelTok(k tokKind) bool { return k == tNonTerm || k == tTerm }

func startsAtom(k tokKind) bool {
	switch k {
	case tTerm, tQuote, tImport, tAs, tCap, tUnderscore, tBackslash,
		tNonTerm, tBra, tSqBra, tCBra, tGtGt, tGt, tLt:
		return true
	}
	return false
}

// seq: [label ':'] seq0, where seq0 is one or more groups of positional
// atoms separated by commas.
func (p *parser) seq() *seq0 {
	s := &seq0{}
	first := p.peek()
	if isLabelTok(first.kind) && p.peekN(1).kind == tColon {
		p.advance()
		p.advance()
		s.label, s.hasLabel = first.text, true
	}
	var groups [][]atom0
	for {
		if !startsAtom(p.peek().kind) {
			if len(groups) == 0 {
				p.unexpected()
			}
			break
		}
		g := []atom0{p.atom()}
		for p.peek().kind == tComma {
			p.advance()
			g = append(g, p.atom())
		}
		groups = append(groups, g)
	}
	last := groups[len(groups)-1]
	s.loc = span{first.start, last[len(last)-1].span().end}
	s.atoms = p.posel(s.loc, groups)
	return s
}

// posel desugars positional atoms: "a, b  c  d, e" means the sequence
// "a c d" or "b c e", the i-th alternative taking the i-th atom of every
// group (groups of one atom are shared). Note that the alternatives are
// listed from the last index to the first, as the original does.
func (p *parser) posel(loc span, groups [][]atom0) []atom0 {
	n := 1
	for _, g := range groups {
		if len(g) > n {
			n = len(g)
		}
	}
	if n == 1 {
		atoms := make([]atom0, len(groups))
		for i, g := range groups {
			atoms[i] = g[0]
		}
		return atoms
	}
	var seqs []*seq0
	for i := n - 1; i >= 0; i-- {
		atoms := make([]atom0, len(groups))
		for j, g := range groups {
			switch {
			case len(g) == 1:
				atoms[j] = g[0]
			case i < len(g):
				atoms[j] = g[i]
			default:
				p.errorAt(loc, "etherogeneous number of positional atoms in production")
			}
		}
		seqs = append(seqs, &seq0{atoms: atoms, loc: loc})
	}
	return []atom0{&foldAtom0{mode: modeFold, u: &sub0{prod: &prod0{seqs: seqs, loc: loc}}, loc: loc}}
}

// atom: a base atom followed by any number of label selectors.
func (p *parser) atom() atom0 {
	a := p.baseAtom()
	for {
		t := p.peek()
		switch t.kind {
		case tDot:
			p.advance()
			a = &selAtom0{inner: a, loc: join(a.span(), span{t.start, t.end})}
		case tDotLabel:
			p.advance()
			a = &selAtom0{inner: a, label: t.text, hasLabel: true, loc: join(a.span(), span{t.start, t.end})}
		case tDotBra:
			p.advance()
			labels := p.labels()
			k := p.expect(tKet)
			a = multisel(join(a.span(), span{k.start, k.end}), a, labels)
		default:
			return a
		}
	}
}

// multisel desugars a.(l1|...|ln) into (__R ::= a; __R.l1 | ... | __R.ln).
func multisel(loc span, a atom0, labels []string) atom0 {
	ref := func() atom0 { return &foldAtom0{mode: modeFold, u: &nonTerm0{path{sym: reservedSym}}, loc: loc} }
	var seqs []*seq0
	for _, lb := range labels {
		sel := &selAtom0{inner: ref(), label: lb, hasLabel: true, loc: loc}
		seqs = append(seqs, &seq0{atoms: []atom0{sel}, loc: loc})
	}
	bind := &decl0{mode: bindDef, sym: reservedSym, loc: loc,
		prod: &prod0{seqs: []*seq0{{atoms: []atom0{a}, loc: loc}}, loc: loc}}
	return &foldAtom0{mode: modeFold, loc: loc,
		u: &sub0{decls: []*decl0{bind}, prod: &prod0{seqs: seqs, loc: loc}}}
}

// labels: [modif] label ('|' [modif] label)*, with weights expanded.
func (p *parser) labels() []string {
	var ws []int
	var lbs []string
	for {
		ws = append(ws, p.modif())
		t := p.peek()
		if !isLabelTok(t.kind) {
			p.unexpected()
		}
		p.advance()
		lbs = append(lbs, t.text)
		if p.peek().kind != tPipe {
			break
		}
		p.advance()
	}
	var out []string
	for i, n := range expand(ws) {
		for j := 0; j < n; j++ {
			out = append(out, lbs[i])
		}
	}
	return out
}

func (p *parser) baseAtom() atom0 {
	t := p.peek()
	tm := func(k termKind, w string) atom0 {
		p.advance()
		return &termAtom0{t: terminal{kind: k, word: w}, loc: span{t.start, t.end}}
	}
	switch t.kind {
	case tTerm, tQuote, tImport, tAs:
		return tm(termWord, t.text)
	case tCap:
		return tm(termConcat, "")
	case tUnderscore:
		return tm(termEpsilon, "")
	case tBackslash:
		return tm(termCapitalize, "")
	case tGt, tLt:
		p.advance()
		u, s := p.unfoldable()
		mode := modeUnfold
		if t.kind == tLt {
			mode = modeLock
		}
		return &foldAtom0{mode: mode, u: u, loc: join(span{t.start, t.end}, s)}
	}
	u, s := p.unfoldable()
	return &foldAtom0{mode: modeFold, u: u, loc: s}
}

func (p *parser) unfoldable() (unfoldable0, span) {
	t := p.peek()
	switch t.kind {
	case tNonTerm:
		p.advance()
		pa := path{sym: t.text}
		end := t.end
		for p.peek().kind == tSlash {
			p.advance()
			n := p.expect(tNonTerm)
			pa.prefix = append(pa.prefix, pa.sym)
			pa.sym = n.text
			end = n.end
		}
		return &nonTerm0{pa}, span{t.start, end}

	case tBra:
		p.advance()
		decls, pr, subLoc := p.sub()
		k := p.expect(tKet)
		s := span{t.start, k.end}
		if p.peek().kind != tPlus {
			return &sub0{decls: decls, prod: pr}, s
		}
		// (D; P)+  --->  (__R ::= (D; P) (_ | __R); __R)
		pl := p.advance()
		s = span{t.start, pl.end}
		loc := subLoc // the original localizes the desugared nodes on the sub
		ref := func() atom0 { return &foldAtom0{mode: modeFold, u: &nonTerm0{path{sym: reservedSym}}, loc: loc} }
		inner := &foldAtom0{mode: modeFold, u: &sub0{decls: decls, prod: pr}, loc: loc}
		body := &seq0{atoms: []atom0{inner, &foldAtom0{mode: modeFold, u: optsub(ref(), loc), loc: loc}}, loc: loc}
		bind := &decl0{mode: bindDef, sym: reservedSym, prod: &prod0{seqs: []*seq0{body}, loc: loc}, loc: loc}
		return &sub0{decls: []*decl0{bind}, prod: &prod0{seqs: []*seq0{{atoms: []atom0{ref()}, loc: loc}}, loc: loc}}, s

	case tSqBra:
		// [D; P]  --->  (_ | (D; P))
		p.advance()
		decls, pr, subLoc := p.sub()
		k := p.expect(tSqKet)
		inner := &foldAtom0{mode: modeFold, u: &sub0{decls: decls, prod: pr}, loc: subLoc}
		return optsub(inner, subLoc), span{t.start, k.end}

	case tCBra:
		p.advance()
		decls, pr, _ := p.sub()
		k := p.expect(tCKet)
		return &sub0{mobile: true, decls: decls, prod: pr}, span{t.start, k.end}

	case tGtGt:
		// >> D; P <<  --->  (D; P with every atom unfolded)
		p.advance()
		decls, pr, _ := p.sub()
		k := p.expect(tLtLt)
		return &sub0{decls: decls, prod: deepUnfoldProd(pr)}, span{t.start, k.end}
	}
	p.unexpected()
	return nil, span{}
}

// optsub builds (_ | a).
func optsub(a atom0, loc span) *sub0 {
	eps := &termAtom0{t: terminal{kind: termEpsilon}, loc: loc}
	return &sub0{prod: &prod0{loc: loc, seqs: []*seq0{
		{atoms: []atom0{eps}, loc: loc},
		{atoms: []atom0{a}, loc: loc},
	}}}
}

// sub: (decl ';')* prod, the body of any bracketed group.
func (p *parser) sub() ([]*decl0, *prod0, span) {
	var decls []*decl0
	start := p.peek().start
	for {
		t := p.peek()
		next := p.peekN(1).kind
		switch {
		case t.kind == tNonTerm && (next == tDef || next == tAssign):
			d := p.decl()
			p.expect(tEOL)
			decls = append(decls, d)
		case t.kind == tImport && next == tQuote:
			// yacc resolves this shift/reduce conflict in favour of
			// the import directive, so "(import "x" ...)" is not a
			// sequence of terminals.
			p.importDecl()
		default:
			pr := p.prod()
			return decls, pr, span{start, pr.loc.end}
		}
	}
}

// ---- deep unfolding (>> ... <<) ----

func deepUnfoldProd(pr *prod0) *prod0 {
	out := &prod0{loc: pr.loc}
	for _, s := range pr.seqs {
		ns := *s
		ns.atoms = make([]atom0, len(s.atoms))
		for i, a := range s.atoms {
			ns.atoms[i] = deepUnfoldAtom(a)
		}
		out.seqs = append(out.seqs, &ns)
	}
	return out
}

func deepUnfoldAtom(a atom0) atom0 {
	switch a := a.(type) {
	case *foldAtom0:
		if a.mode == modeLock {
			return a // locked atoms are exactly what >> << must not touch
		}
		u := a.u
		if s, ok := u.(*sub0); ok {
			u = &sub0{mobile: s.mobile, decls: s.decls, prod: deepUnfoldProd(s.prod)}
		}
		return &foldAtom0{mode: modeUnfold, u: u, loc: a.loc}
	case *selAtom0:
		return &selAtom0{inner: deepUnfoldAtom(a.inner), label: a.label, hasLabel: a.hasLabel, loc: a.loc}
	}
	return a
}
