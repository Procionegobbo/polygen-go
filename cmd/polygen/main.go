// Command polygen generates random sentences from Polygen grammar files.
//
// It mirrors the command line of the original OCaml program:
//
//	polygen [OPTION]... SOURCES...
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Procionegobbo/polygen-go"
)

const version = "1.0.6-go"

type mode int

const (
	modeGenerate mode = iota
	modeCheck
	modePreprocess
)

type config struct {
	mode    mode
	times   int
	start   string
	labels  []string
	seed    *int64
	eof     string
	verbose bool
	warnLvl int
	out     io.Writer
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process-global bits, so that it can be tested.
func run(args []string, stdout, stderr io.Writer) int {
	cfg := config{times: 1, start: polygen.DefaultStart, eof: "\n", warnLvl: 1, out: stdout}
	var outFile *os.File

	fs := flag.NewFlagSet("polygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { usage(fs, stderr) }
	help := fs.Bool("help", false, "display this help message")
	fs.Func("eof", "use string `STR` as end-of-file (default: STR = \"\\n\")", func(s string) error {
		v, err := polygen.Unquote(s)
		if err != nil {
			return fmt.Errorf("%v in -eof argument", err)
		}
		cfg.eof = v
		return nil
	})
	fs.BoolFunc("info", "alias for '-S I'", func(string) error { cfg.start = "I"; return nil })
	fs.Func("l", "add `LABEL` to initial active label environment", func(s string) error {
		cfg.labels = append(cfg.labels, s)
		return nil
	})
	fs.Func("o", "output to `DEST` file", func(s string) error {
		f, err := os.Create(s)
		if err != nil {
			return fmt.Errorf("cannot open file '%s' for output", s)
		}
		outFile, cfg.out = f, f
		return nil
	})
	fs.BoolFunc("pedantic", "set warning level to maximum", func(string) error { cfg.warnLvl = 3; return nil })
	fs.BoolFunc("pre", "output preprocessed source grammar", func(string) error { cfg.mode = modePreprocess; return nil })
	fs.Func("seed", "pass integer `N` as random seed", func(s string) error {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		cfg.seed = &n
		return nil
	})
	fs.Func("S", "use `SYM` as starting non-terminal symbol (default: SYM = S)", func(s string) error {
		cfg.start = s
		return nil
	})
	fs.BoolFunc("t", "check source grammar", func(string) error { cfg.mode = modeCheck; return nil })
	fs.BoolVar(&cfg.verbose, "v", false, "be verbose")
	fs.IntVar(&cfg.times, "X", 1, "iterate generation for `N` times")
	fs.IntVar(&cfg.warnLvl, "W", 1, "set warning pedantry at level `N`")

	if len(args) == 0 {
		usage(fs, stdout)
		return 0
	}

	// The standard flag package stops at the first non-flag argument,
	// while the original accepts options and sources in any order: parse
	// repeatedly, collecting one source at a time.
	var sources []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		sources = append(sources, rest[0])
		args = rest[1:]
	}
	if *help {
		usage(fs, stdout)
		return 0
	}
	if outFile != nil {
		defer outFile.Close()
	}

	for _, src := range sources {
		if err := runSource(cfg, src, stderr); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

func runSource(cfg config, source string, stderr io.Writer) error {
	msg := func(format string, a ...any) {
		if cfg.verbose {
			fmt.Fprintf(cfg.out, "* "+format+"\n", a...)
		}
	}

	msg("loading source file \"%s\"...", source)
	src, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("cannot parse from file \"%s\"", source)
	}
	msg("checking grammar...")
	g, err := polygen.Parse(source, src)
	var warnings []polygen.Warning
	var perr *polygen.Error
	switch {
	case g != nil:
		warnings = g.Warnings()
	case errors.As(err, &perr):
		warnings = perr.Warnings
	}
	for _, w := range warnings {
		if w.Level <= cfg.warnLvl {
			fmt.Fprintf(stderr, "warning: %s\n", w)
		}
	}
	if err != nil {
		return err
	}
	if cfg.mode != modePreprocess && !g.Has(cfg.start) {
		return fmt.Errorf("undefined start symbol '%s'", cfg.start)
	}

	switch cfg.mode {
	case modeCheck:
		return nil
	case modePreprocess:
		msg("preprocessing grammar...")
		fmt.Fprintf(cfg.out, "%s\n", g.Preprocessed())
		return nil
	}

	msg("preprocessing grammar...")
	opts := []polygen.Option{polygen.WithLabels(cfg.labels...)}
	if cfg.seed != nil {
		opts = append(opts, polygen.WithSeed(*cfg.seed))
	}
	gen := g.NewGenerator(opts...)

	msg("PRNG seed: %d", gen.Seed())
	msg("EOF string: \"%s\"", polygen.Escape(cfg.eof))
	msg("initial label environment: {%s}", strings.Join(sortedUnique(cfg.labels), ", "))
	msg("generator output:")

	for i := 0; i < cfg.times; i++ {
		text, err := gen.Generate(cfg.start)
		if err != nil {
			return err
		}
		fmt.Fprintf(cfg.out, "%s%s", text, cfg.eof)
	}
	return nil
}

func sortedUnique(ss []string) []string {
	m := map[string]bool{}
	var out []string
	for _, s := range ss {
		if !m[s] {
			m[s] = true
			out = append(out, s)
		}
	}
	// tiny insertion sort, keeps imports minimal
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func usage(fs *flag.FlagSet, w io.Writer) {
	fmt.Fprintf(w, "Polygen (type 2) v%s - Go port of http://www.polygen.org\n", version)
	fmt.Fprintf(w, "Original by Manta/Spinning Kids alias Alvise Spano' anno MMII ac insequenti fecit.\n\n")
	fmt.Fprintf(w, "usage: polygen [OPTION]... SOURCES...\n\n")
	fmt.Fprintf(w, " SOURCE     source file(s) providing grammar definition\n\n OPTION\n")
	fs.SetOutput(w)
	fs.PrintDefaults()
}
