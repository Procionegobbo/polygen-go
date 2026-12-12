package polygen

import "fmt"

// checker performs the static checks of the original check.ml that are
// actually enabled there:
//
//   - every referenced non-terminal is defined (error);
//   - no symbol unfolds itself, directly or not (error);
//   - useless permutations, useless unfoldings and unfoldings of
//     assignment-bound symbols (warnings, level 2).
//
// The termination checker of the original is commented out in its source,
// so it is not ported.
type checker struct {
	li       *lineIndex
	warnings []Warning
	uid      int
}

func (c *checker) warn(level int, s span, msg string) {
	c.warnings = append(c.warnings, Warning{Level: level, Loc: c.li.loc(s), Msg: msg})
}

func (c *checker) fail(s span, msg string) {
	panic(bail{&Error{Loc: c.li.loc(s), Msg: msg}})
}

// env is a scope: a list of bindings plus the enclosing scope. Lookup
// returns the first binding with the given name, innermost scope first,
// mirroring the association lists of the original.
type env[T any] struct {
	names  []string
	values []T
	parent *env[T]
}

func (e *env[T]) bind(names []string, values []T) *env[T] {
	return &env[T]{names: names, values: values, parent: e}
}

func (e *env[T]) lookup(p path) (T, bool) {
	var zero T
	if len(p.prefix) > 0 {
		return zero, false // qualified (imported) names are not supported
	}
	for s := e; s != nil; s = s.parent {
		for i, n := range s.names {
			if n == p.sym {
				return s.values[i], true
			}
		}
	}
	return zero, false
}

func check(li *lineIndex, decls []*decl0) (warnings []Warning, err error) {
	c := &checker{li: li}
	defer func() {
		if r := recover(); r != nil {
			b, ok := r.(bail)
			if !ok {
				panic(r)
			}
			warnings, err = c.warnings, b.err
		}
	}()
	c.flat(decls)
	c.unfolding(decls)
	return c.warnings, nil
}

// ---- flat checker: undefined symbols and useless permutations ----

func (c *checker) flat(decls []*decl0) {
	var e *env[*prod0]
	c.flatDecls(declareProds(e, decls), decls)
}

func declareProds(e *env[*prod0], decls []*decl0) *env[*prod0] {
	names := make([]string, len(decls))
	values := make([]*prod0, len(decls))
	for i, d := range decls {
		names[i], values[i] = d.sym, d.prod
	}
	return e.bind(names, values)
}

func (c *checker) flatDecls(e *env[*prod0], decls []*decl0) {
	for _, d := range decls {
		c.flatProd(e, d.prod)
	}
}

func (c *checker) flatProd(e *env[*prod0], p *prod0) {
	for _, s := range p.seqs {
		c.uselessPermutations(s.atoms)
		for _, a := range s.atoms {
			c.flatAtom(e, a)
		}
	}
}

func (c *checker) flatAtom(e *env[*prod0], a atom0) {
	switch a := a.(type) {
	case *selAtom0:
		c.flatAtom(e, a.inner)
	case *foldAtom0:
		switch u := a.u.(type) {
		case *nonTerm0:
			if _, ok := e.lookup(u.p); !ok {
				c.fail(a.loc, fmt.Sprintf("undefined non-terminal symbol '%s'", u.p))
			}
		case *sub0:
			e2 := declareProds(e, u.decls)
			c.flatDecls(e2, u.decls)
			c.flatProd(e2, u.prod)
		}
	}
}

// A sequence with a single mobile group {...} has nothing to permute with.
func (c *checker) uselessPermutations(atoms []atom0) {
	var locs []span
	for _, a := range atoms {
		if isMobile(a) {
			locs = append(locs, a.span())
		}
	}
	if len(locs) == 1 {
		c.warn(2, locs[0], "useless permutation")
	}
}

func isMobile(a atom0) bool {
	switch a := a.(type) {
	case *selAtom0:
		return isMobile(a.inner)
	case *foldAtom0:
		s, ok := a.u.(*sub0)
		return ok && s.mobile
	}
	return false
}

// ---- unfolding checker: cyclic and useless unfoldings ----

type unfoldInfo struct {
	uid  int
	mode bindMode
	prod *prod0
}

func (c *checker) declareUnfold(e *env[unfoldInfo], decls []*decl0) *env[unfoldInfo] {
	names := make([]string, len(decls))
	values := make([]unfoldInfo, len(decls))
	for i, d := range decls {
		c.uid++
		names[i], values[i] = d.sym, unfoldInfo{c.uid, d.mode, d.prod}
	}
	return e.bind(names, values)
}

func (c *checker) unfolding(decls []*decl0) {
	var e *env[unfoldInfo]
	c.unfoldDecls(c.declareUnfold(e, decls), nil, decls)
}

func (c *checker) unfoldDecls(e *env[unfoldInfo], uids []int, decls []*decl0) {
	for _, d := range decls {
		info, _ := e.lookup(path{sym: d.sym})
		c.unfoldProd(e, append(uids[:len(uids):len(uids)], info.uid), d.prod)
	}
}

func (c *checker) unfoldProd(e *env[unfoldInfo], uids []int, p *prod0) {
	for _, s := range p.seqs {
		for _, a := range s.atoms {
			c.unfoldAtom(e, uids, a)
		}
	}
}

func (c *checker) unfoldAtom(e *env[unfoldInfo], uids []int, a atom0) {
	switch a := a.(type) {
	case *selAtom0:
		c.unfoldAtom(e, uids, a.inner)
	case *foldAtom0:
		if s, ok := a.u.(*sub0); ok && a.mode == modeUnfold && len(s.prod.seqs) == 1 {
			c.warn(2, a.loc, "useless unfolding")
		}
		switch u := a.u.(type) {
		case *nonTerm0:
			if a.mode != modeUnfold {
				return
			}
			// Note: as in the original, the unfolded production is
			// checked in the environment of the unfolding site.
			info, _ := e.lookup(u.p)
			if info.mode == bindAssign {
				c.warn(2, a.loc, fmt.Sprintf("unfolding of assignment-bound symbol '%s'", u.p))
			}
			for _, id := range uids {
				if id == info.uid {
					c.fail(a.loc, fmt.Sprintf("cyclic unfolding of symbol '%s'", u.p))
				}
			}
			c.unfoldProd(e, append(uids[:len(uids):len(uids)], info.uid), info.prod)
		case *sub0:
			e2 := c.declareUnfold(e, u.decls)
			c.unfoldDecls(e2, uids, u.decls)
			c.unfoldProd(e2, uids, u.prod)
		}
	}
}
