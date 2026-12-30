package main

import (
	"testing"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

func TestResolvePeerTarget(t *testing.T) {
	devs := []storage.TrustedDevice{
		{DeviceID: "aaaa1111bbbb2222", Name: "MacBook Pro"},
		{DeviceID: "cccc3333dddd4444", Name: "Samsung A14", Favorite: true},
		{DeviceID: "eeee5555ffff6666", Name: "Samsung Tab"},
	}

	got, err := resolvePeerTarget(devs, "")
	if err != nil || got.DeviceID != "cccc3333dddd4444" {
		t.Fatalf("expected favorite default, got %+v err=%v", got, err)
	}

	got, err = resolvePeerTarget(devs, "aaaa1111bbbb2222")
	if err != nil || got.Name != "MacBook Pro" {
		t.Fatalf("expected exact ID match, got %+v err=%v", got, err)
	}

	got, err = resolvePeerTarget(devs, "eeee55")
	if err != nil || got.Name != "Samsung Tab" {
		t.Fatalf("expected prefix match, got %+v err=%v", got, err)
	}

	got, err = resolvePeerTarget(devs, "a14")
	if err != nil || got.Name != "Samsung A14" {
		t.Fatalf("expected case-insensitive substring match, got %+v err=%v", got, err)
	}

	if _, err := resolvePeerTarget(devs, "samsung"); err == nil {
		t.Fatalf("expected ambiguity error for 'samsung'")
	}
	if _, err := resolvePeerTarget(devs, "missing"); err == nil {
		t.Fatalf("expected not-found error for 'missing'")
	}
}
