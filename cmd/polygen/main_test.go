package main

import (
	"bytes"
	"os"
	"testing"
)

func TestCLI(t *testing.T) {
	var out, errb bytes.Buffer
	// options and sources can be mixed, as in the original
	code := run([]string{"-seed", "42", "../../testdata/mobile.grm", "-X", "20"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, errb.String())
	}
	want, _ := os.ReadFile("../../testdata/mobile.seed42.golden")
	if out.String() != string(want) {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}

func TestCLIError(t *testing.T) {
	var out, errb bytes.Buffer
	f := t.TempDir() + "/bad.grm"
	os.WriteFile(f, []byte("S ::= A ;"), 0o644)
	if code := run([]string{f}, &out, &errb); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	want := "warning: undefined symbol 'I': option -info won't work\nerror: " + f + ": undefined non-terminal symbol 'A' at line 1, col 6-7\n"
	if errb.String() != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", errb.String(), want)
	}
}
