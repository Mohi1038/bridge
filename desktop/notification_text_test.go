package main

import (
	"strings"
	"testing"
)

func TestSafeToastTextEscapesPowerShellAndCDATADelimiters(t *testing.T) {
	got := safeToastText("hello\r\n\"@ $(Get-Process) `x ]]><text>")

	if strings.ContainsAny(got, "\r\n") || strings.Contains(got, "]]>") {
		t.Fatalf("unsafe toast text: %q", got)
	}
	if !strings.Contains(got, "`$") || !strings.Contains(got, "``x") {
		t.Fatalf("PowerShell interpolation was not escaped: %q", got)
	}
}
