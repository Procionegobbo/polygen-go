package polygen

import (
	"fmt"
	"sort"
)

// Loc is a location in a grammar source. Lines are 1-based and columns are
// 0-based byte offsets from the start of the line, as in the original.
type Loc struct {
	File            string
	Line, Col       int
	EndLine, EndCol int
}

// String formats the location the way the original Polygen does,
// for example "at line 3, col 4-9".
func (l Loc) String() string {
	switch {
	case l.Line == l.EndLine && l.Col == l.EndCol:
		return fmt.Sprintf("at line %d, col %d", l.Line, l.Col)
	case l.Line == l.EndLine:
		return fmt.Sprintf("at line %d, col %d-%d", l.Line, l.Col, l.EndCol)
	default:
		return fmt.Sprintf("from line %d, col %d to line %d, col %d", l.Line, l.Col, l.EndLine, l.EndCol)
	}
}

// Error is a syntax or semantic error found in a grammar.
//
// It implements the error interface, so callers can simply treat it as an
// error, or use errors.As to get at the location.
type Error struct {
	Loc *Loc // nil when the error has no position
	Msg string
	// Warnings found before the error, if any.
	Warnings []Warning
}

func (e *Error) Error() string {
	if e.Loc == nil {
		return e.Msg
	}
	return fmt.Sprintf("%s: %s %s", e.Loc.File, e.Msg, e.Loc)
}

// Warning is a non fatal diagnostic produced while checking a grammar.
// Level goes from 1 (always shown by the original CLI) to 3 (pedantic).
type Warning struct {
	Level int
	Loc   *Loc
	Msg   string
}

func (w Warning) String() string {
	if w.Loc == nil {
		return w.Msg
	}
	return fmt.Sprintf("%s: %s %s", w.Loc.File, w.Msg, w.Loc)
}

// span is a half-open byte range [start, end) in the source.
type span struct{ start, end int }

func join(a, b span) span { return span{a.start, b.end} }

// lineIndex converts byte offsets to line/column pairs.
type lineIndex struct {
	file   string
	starts []int // byte offset at which each line begins
}

func newLineIndex(file string, lineStarts []int) *lineIndex {
	return &lineIndex{file: file, starts: lineStarts}
}

func (li *lineIndex) pos(off int) (line, col int) {
	// number of line starts <= off
	n := sort.Search(len(li.starts), func(i int) bool { return li.starts[i] > off })
	return n, off - li.starts[n-1]
}

func (li *lineIndex) loc(s span) *Loc {
	l, c := li.pos(s.start)
	el, ec := li.pos(s.end)
	return &Loc{File: li.file, Line: l, Col: c, EndLine: el, EndCol: ec}
}

// bail is used with panic/recover inside the parser and the checker to
// abort at the first error, like the original which simply exits.
type bail struct{ err *Error }
