package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseSendPathsFromArgs(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "alpha.txt")
	f2 := filepath.Join(dir, "beta.txt")
	if err := os.WriteFile(f1, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}

	gotDirect := parseSendPathsFromArgs([]string{"--send", f1, f2})
	want := []string{f1, f2}
	if !reflect.DeepEqual(gotDirect, want) {
		t.Fatalf("parseSendPathsFromArgs(--send at index 0) = %v, want %v", gotDirect, want)
	}

	got := parseSendPathsFromArgs([]string{"-psn_0_12345", "--send", f1, f2})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSendPathsFromArgs(-psn + --send) = %v, want %v", got, want)
	}

	gotBare := parseSendPathsFromArgs([]string{f1})
	if !reflect.DeepEqual(gotBare, []string{f1}) {
		t.Fatalf("parseSendPathsFromArgs(bare) = %v, want [%s]", gotBare, f1)
	}

	gotEmpty := parseSendPathsFromArgs([]string{"-psn_0_999", "--flag"})
	if len(gotEmpty) != 0 {
		t.Fatalf("expected empty slice, got %v", gotEmpty)
	}
}
