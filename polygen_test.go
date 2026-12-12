package polygen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The *.golden files in testdata were produced by the original OCaml
// Polygen (1.0.6) on the grammars next to them. Matching them byte for byte
// proves the port is faithful, random choices included.

func grammars(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("testdata/*.grm")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test grammars: %v", err)
	}
	return files
}

func golden(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSeededGenerationMatchesOriginal(t *testing.T) {
	for _, file := range grammars(t) {
		g, err := ParseFile(file)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, seed := range []int64{1, 42, 1000} {
			name := fmt.Sprintf("%s/seed%d", filepath.Base(file), seed)
			t.Run(name, func(t *testing.T) {
				gen := g.NewGenerator(WithSeed(seed))
				var b strings.Builder
				for i := 0; i < 20; i++ {
					s, err := gen.Generate("S")
					if err != nil {
						t.Fatal(err)
					}
					b.WriteString(s + "\n")
				}
				want := golden(t, strings.TrimSuffix(file, ".grm")+fmt.Sprintf(".seed%d.golden", seed))
				if got := b.String(); got != want {
					t.Errorf("output differs from the original\n--- got\n%s\n--- want\n%s", got, want)
				}
			})
		}
	}
}

func TestShuffleMatchesOriginal(t *testing.T) {
	for _, file := range grammars(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			g, err := ParseFile(file)
			if err != nil {
				t.Fatal(err)
			}
			gen := g.NewGenerator(WithSeed(5), WithShuffle(true))
			var b strings.Builder
			for i := 0; i < 30; i++ {
				s, _ := gen.Generate("S")
				b.WriteString(s + "\n")
			}
			if got, want := b.String(), golden(t, strings.TrimSuffix(file, ".grm")+".shuffle5.golden"); got != want {
				t.Errorf("output differs from the original\n--- got\n%s\n--- want\n%s", got, want)
			}
		})
	}
}

func TestPreprocessedMatchesOriginal(t *testing.T) {
	for _, file := range grammars(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			g, err := ParseFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := g.Preprocessed()+"\n", golden(t, strings.TrimSuffix(file, ".grm")+".pre.golden"); got != want {
				t.Errorf("preprocessed grammar differs\n--- got\n%q\n--- want\n%q", got, want)
			}
		})
	}
}

// Error messages, as printed by the original after "error: ".
func TestErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"S ::= a b", `g: unexpected empty token at line 1, col 9`},
		{"S ::= a ; ;", `g: unexpected token ";" at line 1, col 10-11`},
		{"S ::= A ;", `g: undefined non-terminal symbol 'A' at line 1, col 6-7`},
		{"S ::= >S ;", `g: cyclic unfolding of symbol 'S' at line 1, col 6-8`},
		{"S ::= a, b c, d, e ;", `g: etherogeneous number of positional atoms in production at line 1, col 6-18`},
		{"S ::= a ## b;", `g: illegal character '#' at line 1, col 8-9`},
		{"S ::= \"a\tb\";", `g: illegal character '\t' within quote at line 1, col 8-9`},
		{"S ::= \"a\\qb\";", `g: illegal character '\\' within quote at line 1, col 8-9`},
		{"S ::= a (* open\n", `g: lexing: empty token from line 1, col 15 to line 2, col 0`},
		{"S ::= \"open\n", `g: illegal character '\n' within quote at line 1, col 11-12`},
		{"S ::= (import \"x\" b);", `g: unexpected token "b" at line 1, col 18-19`},
	}
	for _, c := range cases {
		_, err := Parse("g", []byte(c.src))
		var perr *Error
		if !errors.As(err, &perr) {
			t.Errorf("%q: got %v, want *Error", c.src, err)
			continue
		}
		if err.Error() != c.want {
			t.Errorf("%q:\n got  %s\n want %s", c.src, err, c.want)
		}
	}
}

func TestWarnings(t *testing.T) {
	g, err := Parse("g", []byte("S ::= {a} b | >(c) | >X ; X := x ;"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range g.Warnings() {
		got = append(got, fmt.Sprintf("%d %s", w.Level, w))
	}
	want := []string{
		"1 undefined symbol 'I': option -info won't work",
		"2 g: useless permutation at line 1, col 6-9",
		"2 g: useless unfolding at line 1, col 14-18",
		"2 g: unfolding of assignment-bound symbol 'X' at line 1, col 21-23",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRender(t *testing.T) {
	g := MustParse("g", `S ::= \ hello ^ world "!" \ _ ^ x ; I ::= x;`)
	s, err := g.NewGenerator().Generate("S")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Helloworld !X"; s != want {
		t.Errorf("got %q, want %q", s, want)
	}
}

func TestAssignmentIsMemoizedPerGeneration(t *testing.T) {
	g := MustParse("g", `S ::= C C C C C C C C; C := a | b | c | d | e; I ::= x;`)
	gen := g.NewGenerator(WithSeed(3))
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		s, _ := gen.Generate("S")
		w := strings.Fields(s)
		for _, x := range w {
			if x != w[0] {
				t.Fatalf("assignment produced different values in one sentence: %q", s)
			}
		}
		seen[w[0]] = true
	}
	if len(seen) < 2 {
		t.Errorf("assignment never changed between generations")
	}
}

func TestStartAndLabels(t *testing.T) {
	g := MustParse("g", `S ::= x; T ::= a: one | b: two; I ::= x;`)
	if _, err := g.NewGenerator().Generate("Nope"); err == nil {
		t.Error("expected an error for an undefined start symbol")
	}
	for i := 0; i < 20; i++ {
		s, _ := g.NewGenerator(WithLabels("b")).Generate("T")
		if s != "two" {
			t.Fatalf("label b not honoured: %q", s)
		}
	}
}

func TestRunawayRecursion(t *testing.T) {
	g := MustParse("g", `S ::= x S; I ::= x;`)
	_, err := g.NewGenerator(WithMaxDepth(1000)).Generate("S")
	if !errors.Is(err, ErrTooDeep) {
		t.Errorf("got %v, want ErrTooDeep", err)
	}
}

// A Grammar must be usable from many goroutines at once (run with -race).
func TestConcurrentGenerators(t *testing.T) {
	g, err := ParseFile("testdata/labels.grm")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := g.NewGenerator(WithSeed(9)).Generate("S")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if got, _ := g.NewGenerator(WithSeed(9)).Generate("S"); got != want {
					t.Errorf("got %q, want %q", got, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestUnquote(t *testing.T) {
	s, err := Unquote(`a\n\233\"`)
	if err != nil || s != "a\n\xe9\"" {
		t.Errorf("got %q, %v", s, err)
	}
	if _, err := Unquote("a\tb"); err == nil {
		t.Error("expected an error")
	}
}

// Extension: UTF-8 words outside quotes, with Unicode capitalization.
func TestUTF8Words(t *testing.T) {
	g := MustParse("g", `S ::= \ città ^ "," \ èra sautéed ; I ::= x;`)
	s, err := g.NewGenerator().Generate("S")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Città, Èra sautéed"; s != want {
		t.Errorf("got %q, want %q", s, want)
	}
}
