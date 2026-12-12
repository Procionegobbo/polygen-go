package polygen

import (
	"errors"
	"fmt"
	"strconv"
)

// tokKind enumerates the lexical tokens of the Polygen Meta Language.
// The names mirror the tokens of the original lexer.mll.
type tokKind int

const (
	tEOF        tokKind = iota
	tEOL                // ;
	tColon              // :
	tBra                // (
	tKet                // )
	tSqBra              // [
	tSqKet              // ]
	tDef                // ::=
	tAssign             // :=
	tPipe               // |
	tGt                 // >
	tGtGt               // >>
	tLt                 // <
	tLtLt               // <<
	tCBra               // {
	tCKet               // }
	tStar               // *
	tPlus               // +
	tMinus              // -
	tCap                // ^
	tUnderscore         // _
	tDot                // .
	tComma              // ,
	tDotBra             // .(
	tQuote              // "..."
	tBackslash          // \
	tImport             // import
	tAs                 // as
	tSlash              // /
	tTerm               // lowercase identifier
	tNonTerm            // capitalised identifier
	tDotLabel           // .label
	tIllegal            // lexical error, see token.err
)

// token is a lexed token. start and end are byte offsets in the source.
// lexeme is the text OCaml's Lexing.lexeme would report for this token:
// for quoted strings it is the closing quote, because the original lexer
// matches strings piecewise. It is only used in error messages.
type token struct {
	kind       tokKind
	text       string // identifier, label or unescaped string value
	lexeme     string
	start, end int // span of the whole token
	lexStart   int // span of lexeme
	lexEnd     int
	err        string // for tIllegal
}

// lexer turns the whole source into tokens up front.
//
// The original lexer is pulled lazily by the yacc parser; lexing everything
// in advance is simpler and, since a lexical error becomes an tIllegal token
// that stops the stream, the parser still reports it only when it reaches it.
type lexer struct {
	src  []byte
	pos  int
	toks []token
	// lines holds the offset at which each line starts. As in the
	// original, only newlines seen between tokens or inside comments
	// count: a newline inside a quote is an error anyway.
	lines []int
}

func lex(src []byte) ([]token, []int) {
	l := &lexer{src: src, lines: []int{0}}
	for {
		t := l.next()
		l.toks = append(l.toks, t)
		if t.kind == tEOF || t.kind == tIllegal {
			return l.toks, l.lines
		}
	}
}

func (l *lexer) peekAt(i int) byte {
	if l.pos+i < len(l.src) {
		return l.src[l.pos+i]
	}
	return 0
}

func (l *lexer) hasPrefix(s string) bool {
	return len(l.src)-l.pos >= len(s) && string(l.src[l.pos:l.pos+len(s)]) == s
}

func (l *lexer) illegal(start, end int, msg string) token {
	return token{kind: tIllegal, start: start, end: end, lexStart: start, lexEnd: end,
		lexeme: string(l.src[start:end]), err: msg}
}

func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isAlnum(c byte) bool { return isLower(c) || isUpper(c) || isDigit(c) }

// simple maps one and two character punctuation to tokens. Longest match
// wins, as in ocamllex, so multi character operators are tried first.
var punct = []struct {
	s string
	k tokKind
}{
	{"::=", tDef}, {":=", tAssign}, {">>", tGtGt}, {"<<", tLtLt}, {".(", tDotBra},
	{";", tEOL}, {":", tColon}, {"(", tBra}, {")", tKet}, {"[", tSqBra}, {"]", tSqKet},
	{"|", tPipe}, {">", tGt}, {"<", tLt}, {"{", tCBra}, {"}", tCKet}, {"*", tStar},
	{"+", tPlus}, {"-", tMinus}, {"^", tCap}, {"_", tUnderscore}, {",", tComma},
	{"\\", tBackslash}, {"/", tSlash},
}

func (l *lexer) next() token {
	// skip blanks, newlines and comments
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == ' ' || c == '\t':
			l.pos++
		case c == '\n':
			l.pos++
			l.lines = append(l.lines, l.pos)
		case c == '\r' && l.peekAt(1) == '\n':
			l.pos += 2
			l.lines = append(l.lines, l.pos)
		case l.hasPrefix("(*"):
			// Comments end at the first "*)": the original lexer looks
			// like it supports nesting but in fact returns to normal
			// lexing at the first closing marker.
			l.pos += 2
			for {
				if l.pos >= len(l.src) {
					// ocamllex reports the last character read
					return l.illegal(l.pos-1, l.pos, "lexing: empty token")
				}
				if l.hasPrefix("*)") {
					l.pos += 2
					break
				}
				if l.src[l.pos] == '\n' {
					l.lines = append(l.lines, l.pos+1)
				} else if l.hasPrefix("\r\n") {
					l.pos++
					l.lines = append(l.lines, l.pos+1)
				}
				l.pos++
			}
		default:
			goto tok
		}
	}
tok:
	start := l.pos
	if l.pos >= len(l.src) {
		return token{kind: tEOF, start: start, end: start, lexStart: start, lexEnd: start}
	}
	c := l.src[l.pos]

	mk := func(k tokKind, n int, text string) token {
		l.pos += n
		return token{kind: k, text: text, lexeme: string(l.src[start:l.pos]),
			start: start, end: l.pos, lexStart: start, lexEnd: l.pos}
	}

	switch {
	case c == '"':
		return l.quote()
	case c == '.' && isAlnum(l.peekAt(1)):
		n := 1
		for isAlnum(l.peekAt(n)) {
			n++
		}
		return mk(tDotLabel, n, string(l.src[start+1:start+n]))
	case c == '.':
		if l.peekAt(1) == '(' {
			return mk(tDotBra, 2, "")
		}
		return mk(tDot, 1, "")
	case isLower(c) || isDigit(c) || c == '\'' || c >= 0x80:
		// Extension: bytes >= 0x80 are accepted in words, so that UTF-8
		// words such as "città" can be written without quotes. The
		// original rejects them, so no valid grammar changes meaning.
		n := 1
		for d := l.peekAt(n); isAlnum(d) || d == '\'' || d >= 0x80; d = l.peekAt(n) {
			n++
		}
		word := string(l.src[start : start+n])
		switch word {
		case "import":
			return mk(tImport, n, word)
		case "as":
			return mk(tAs, n, word)
		}
		return mk(tTerm, n, word)
	case isUpper(c):
		n := 1
		for isAlnum(l.peekAt(n)) {
			n++
		}
		return mk(tNonTerm, n, string(l.src[start:start+n]))
	}
	for _, p := range punct {
		if l.hasPrefix(p.s) {
			return mk(p.k, len(p.s), "")
		}
	}
	return l.illegal(start, start+1, fmt.Sprintf("illegal character '%s'", ocamlEscape(string([]byte{c}))))
}

// quoteChars is the set of characters the original lexer accepts verbatim
// inside a quoted string (byte 163 is '£' in Latin-1).
var quoteChars = func() [256]bool {
	var t [256]bool
	for c := 'a'; c <= 'z'; c++ {
		t[c] = true
	}
	for c := 'A'; c <= 'Z'; c++ {
		t[c] = true
	}
	for c := '0'; c <= '9'; c++ {
		t[c] = true
	}
	for _, c := range []byte("!$%&/()=?^'[]*+@#<>,.-;:_{}`~| ") {
		t[c] = true
	}
	t[163] = true
	// Extension: accept any non ASCII byte, so that UTF-8 text can be
	// written inside quotes. The original only accepted ASCII (plus '£')
	// and required \ddd escapes for anything else.
	for c := 128; c < 256; c++ {
		t[c] = true
	}
	return t
}()

func (l *lexer) quote() token {
	start := l.pos
	l.pos++ // opening quote
	var out []byte
	for {
		if l.pos >= len(l.src) {
			return l.illegal(l.pos-1, l.pos, "lexing: empty token")
		}
		c := l.src[l.pos]
		switch {
		case c == '"':
			l.pos++
			return token{kind: tQuote, text: string(out), lexeme: `"`, start: start, end: l.pos,
				lexStart: l.pos - 1, lexEnd: l.pos}
		case c == '\\':
			d := l.peekAt(1)
			esc := map[byte]byte{'"': '"', '\\': '\\', 'n': '\n', 'r': '\r', 'b': '\b', 't': '\t'}
			if e, ok := esc[d]; ok {
				out = append(out, e)
				l.pos += 2
				continue
			}
			if isDigit(d) && isDigit(l.peekAt(2)) && isDigit(l.peekAt(3)) {
				s := string(l.src[l.pos+1 : l.pos+4])
				n, _ := strconv.Atoi(s)
				if n > 255 {
					return l.illegal(l.pos, l.pos+4, fmt.Sprintf("illegal escape sequence '\\%s' within quote", s))
				}
				out = append(out, byte(n))
				l.pos += 4
				continue
			}
			return l.illegal(l.pos, l.pos+1, "illegal character '\\\\' within quote")
		case quoteChars[c]:
			out = append(out, c)
			l.pos++
		default:
			return l.illegal(l.pos, l.pos+1, fmt.Sprintf("illegal character '%s' within quote", ocamlEscape(string([]byte{c}))))
		}
	}
}

// ocamlEscape reproduces OCaml's String.escaped, used by the original in
// messages and in the output of -pre.
func ocamlEscape(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b = append(b, '\\', '"')
		case '\\':
			b = append(b, '\\', '\\')
		case '\n':
			b = append(b, '\\', 'n')
		case '\t':
			b = append(b, '\\', 't')
		case '\r':
			b = append(b, '\\', 'r')
		case '\b':
			b = append(b, '\\', 'b')
		default:
			if c >= ' ' && c <= '~' {
				b = append(b, c)
			} else {
				b = append(b, fmt.Sprintf("\\%03d", c)...)
			}
		}
	}
	return string(b)
}

// Unquote interprets s as the body of a Polygen quoted string, expanding
// escape sequences such as \n and \ddd. The CLI uses it for -eof.
func Unquote(s string) (string, error) {
	toks, _ := lex([]byte("\"" + s + "\""))
	if len(toks) == 2 && toks[0].kind == tQuote && toks[1].kind == tEOF {
		return toks[0].text, nil
	}
	if toks[0].kind == tIllegal {
		return "", errors.New(toks[0].err)
	}
	return "", errors.New("parse error")
}

// Escape returns s with special characters escaped like OCaml's
// String.escaped, the inverse of Unquote for printable text.
func Escape(s string) string { return ocamlEscape(s) }
