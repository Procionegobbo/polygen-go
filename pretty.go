package polygen

import "strings"

// Pretty printer for preprocessed grammars, a faithful copy of the one in
// absyn.ml (Absyn1), including its use of backspaces to align "| " under
// the previous line. It backs the -pre option of the CLI.

func tabFor(ind, s string) string { return ind + strings.Repeat(" ", len(s)) }

func prettyTerminal(t terminal) string {
	switch t.kind {
	case termEpsilon:
		return "_"
	case termConcat:
		return "^"
	case termCapitalize:
		return "\\"
	}
	return "\"" + ocamlEscape(t.word) + "\""
}

func prettyAtom(ind string, a atom1) string {
	switch a := a.(type) {
	case *termAtom1:
		return prettyTerminal(a.t)
	case *nonTermAtom1:
		return a.p.String()
	case *selAtom1:
		suff := "."
		if a.hasLabel {
			suff += a.label
		}
		return prettyAtom(ind, a.inner) + suff
	case *subAtom1:
		if len(a.decls) == 0 && len(a.prod.seqs) == 1 {
			return "(" + prettyProd(ind, a.prod) + ")"
		}
		tabs := "( "
		ind2 := tabFor(ind, tabs)
		d := ""
		if len(a.decls) > 0 {
			d = prettyDecls(ind2, a.decls) + ind2
		}
		return tabs + d + prettyProd(ind2, a.prod) + " )"
	}
	return ""
}

func prettySeq(ind string, s *seq1) string {
	lb := ""
	if s.hasLabel {
		lb = s.label + ": "
	}
	parts := make([]string, len(s.atoms))
	for i, a := range s.atoms {
		parts[i] = prettyAtom(ind, a)
	}
	return lb + strings.Join(parts, "\n"+ind)
}

func prettyProd(ind string, p *prod1) string {
	parts := make([]string, len(p.seqs))
	for i, s := range p.seqs {
		parts[i] = prettySeq(ind, s)
	}
	return strings.Join(parts, "\n"+ind+"\b\b| ")
}

func prettyDecl(ind string, b *bind1) string {
	op := "::="
	if b.mode == bindAssign {
		op = ":="
	}
	tabs := b.sym + " " + op + " "
	return tabs + prettyProd(tabFor(ind, tabs), b.prod)
}

func prettyDecls(ind string, decls []*bind1) string {
	parts := make([]string, len(decls))
	for i, d := range decls {
		parts[i] = prettyDecl(ind, d)
	}
	return strings.Join(parts, ";\n"+ind) + ";\n"
}
