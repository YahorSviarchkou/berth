package main

import (
	"bytes"
	"testing"
)

func TestPrintVersion(t *testing.T) {
	var out bytes.Buffer
	if !printVersion([]string{"--version"}, &out) {
		t.Fatal("printVersion(--version) = false")
	}
	if got, want := out.String(), "berth "+version+"\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}

	for _, args := range [][]string{nil, {"-v"}, {"version"}} {
		out.Reset()
		if printVersion(args, &out) || out.Len() != 0 {
			t.Errorf("printVersion(%q) handled the arguments", args)
		}
	}
}
