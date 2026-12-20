package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateLocalRevealPath(t *testing.T) {
	dir := t.TempDir()
	validFile := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(validFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := validateLocalRevealPath(validFile)
	if err != nil || got != validFile {
		t.Fatalf("expected valid file path %q, got %q err=%v", validFile, got, err)
	}
	if got, err := validateLocalRevealPath(""); err != nil || got != "" {
		t.Fatalf("expected empty path noop, got %q err=%v", got, err)
	}
	for _, bad := range []string{
		`\\evil.local\share\file.txt`,
		`//evil.local/share/file.txt`,
		filepath.Join(dir, "does-not-exist.txt"),
		"bad\x00path",
	} {
		if _, err := validateLocalRevealPath(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestResolveInsideDownloadDir(t *testing.T) {
	dlDir := t.TempDir()
	outsideDir := t.TempDir()
	subDir := filepath.Join(dlDir, "docs")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(subDir, "report.pdf")
	if err := os.WriteFile(insideFile, []byte("pdf"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolved, err := resolveInsideDownloadDir(dlDir, "docs/report.pdf")
	if err != nil || filepath.Base(resolved) != "report.pdf" {
		t.Fatalf("expected inside file resolved, got %q err=%v", resolved, err)
	}

	for _, bad := range []string{
		"",
		outsideFile,
		`\\evil\share\a.txt`,
		`C:\Windows\win.ini`,
		"../" + filepath.Base(outsideDir) + "/secret.txt",
	} {
		if _, err := resolveInsideDownloadDir(dlDir, bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}
