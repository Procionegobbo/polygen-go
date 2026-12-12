# polygen-go

A Go port of [Polygen](https://github.com/alvisespano/Polygen), the random sentence generator by Alvise Spanò: you describe a language with a BNF-like grammar, Polygen walks it picking random paths and prints the sentence it built on the way.

The port aims at full behavioural parity with the original 1.0.6:

- same grammar language (PML), including labels, multi-label selection, weights in productions and in label selectors, permutations, unfolding and deep unfolding, locks, positional atoms, local scopes and assignments;
- same diagnostics, with the same wording and positions;
- **same output for the same seed**: `polygen -seed N` here prints exactly what the original prints, because the port reimplements OCaml's random number generator bit for bit and visits the grammar in the same order;
- same "shuffle" selection when no seed is given.

Parity is tested against the original on all the grammars of [polygen-grammars](https://github.com/tajmone/polygen-grammars) and of [polygen-php](https://github.com/Procionegobbo/polygen-php) (281 files, identical `-pre` output and identical seeded output), and by golden files in `testdata/` produced by the original.

## Command line

```sh
go install github.com/Procionegobbo/polygen-go/cmd/polygen@latest
polygen grammar.grm
polygen -X 10 -seed 42 grammar.grm
```

Options are those of the original:

| option | meaning |
|---|---|
| `-S SYM` | start from symbol `SYM` (default `S`) |
| `-info` | alias for `-S I` |
| `-X N` | generate `N` sentences |
| `-seed N` | deterministic generation, same output as the original |
| `-l LABEL` | activate `LABEL` at start (repeatable) |
| `-eof STR` | string printed after each sentence (default `"\n"`, escapes allowed) |
| `-o FILE` | write to `FILE` |
| `-pre` | print the preprocessed grammar |
| `-t` | only check the grammar |
| `-W N`, `-pedantic` | warning level (1 to 3) |
| `-v` | verbose |

Options and grammar files can be given in any order, and several grammar files can be passed at once.

## Library

The engine is the root package, importable by any Go program:

```go
import "github.com/Procionegobbo/polygen-go"

g, err := polygen.ParseFile("paper.grm") // or polygen.Parse(name, []byte(src))
if err != nil {
	log.Fatal(err) // *polygen.Error, with position
}
for _, w := range g.Warnings() {
	log.Println("warning:", w)
}

gen := g.NewGenerator()                  // random seed, shuffling on
text, err := gen.Generate(polygen.DefaultStart)
```

Generators are configured with options:

```go
g.NewGenerator(
	polygen.WithSeed(42),          // reproducible, same output as `polygen -seed 42`
	polygen.WithLabels("pl", "f"), // like -l
	polygen.WithMaxDepth(10000),   // guard against runaway recursion (ErrTooDeep)
	polygen.WithSource(myRand),    // any type with Intn(int) int, e.g. *math/rand.Rand
	polygen.WithShuffle(false),
)
```

A `*Grammar` is immutable and can be shared by many goroutines. A `*Generator` keeps the random state and the shuffle counters, so use one per goroutine. Calling `Generate` repeatedly on the same generator continues the same sequence, like `-X`.

For one-offs there is also `polygen.Generate(src)`, and `polygen.MustParse` for grammars embedded in a program.

## Differences from the original

- Compiled grammar caching (`.grm.o` files written next to the source) is not implemented: parsing is fast enough.
- `import` directives and qualified names (`A/B`) are rejected with a clear error. The original parses them but crashes later, as none of its phases supports them.
- Non-ASCII bytes are accepted inside quotes and in unquoted words, so UTF-8 text such as `città` can be written directly, and `\` capitalizes UTF-8 letters too (`\ èra` gives `Èra`). The original rejects these bytes and needs `\ddd` escapes in quotes (which produce Latin-1 bytes, here as there).
- The start symbol given with `-S` is the one that is checked (the original always checks `S`).
- Generation fails with `ErrTooDeep` instead of overflowing the stack on grammars that never terminate.

## Layout

```
polygen.go        public API (Grammar, Generator, options)
lexer.go          tokens, as in lexer.mll
parser.go         recursive descent parser and desugaring, as in parser.mly
ast.go            parsed grammar (Absyn0)
check.go          static checks (check.ml)
pre.go            preprocessor: unfolding and permutations (pre.ml, Absyn1)
gen.go            generator (gen.ml)
pretty.go         printer used by -pre
errors.go         errors, warnings, locations
internal/ocamlrand  OCaml compatible PRNG
cmd/polygen       command line tool
```

## License

GPL-2.0-or-later, like the original Polygen this is derived from. See [LICENSE](LICENSE).
