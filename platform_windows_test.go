package main

import (
	"testing"
)

func TestWindowsICMP(t *testing.T) {
	if v := probe("", "127.0.0.1"); v < 0 {
		t.Fatalf("no response from local IPv4 loopback, status %d", v)
	}
	if probe("", "") != missing {
		t.Fatal("empty target")
	}
	net := readNetwork()
	t.Logf("IPv4 adapter detected: %v", net.Active.Index > 0)
	if len(executables()) == 0 {
		t.Error("expected a local process list")
	}
}
func TestWindowsPowerShellSyntax(t *testing.T) {
	// Сценарий только разбирается. Правила на машине сборки не применяются.
	if err := shell("$ErrorActionPreference='Stop'; [void][scriptblock]::Create($env:PL_PARSE)", []string{"PL_PARSE=" + policy}); err != nil {
		t.Fatal(err)
	}
}
