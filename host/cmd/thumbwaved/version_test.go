package main

import "testing"

func TestFormatVersion(t *testing.T) {
	if version != "dev" {
		t.Fatalf("default version = %q, want %q", version, "dev")
	}
	if got := formatVersion("thumbwaved", version); got != "thumbwaved dev\n" {
		t.Fatalf("formatVersion default = %q, want %q", got, "thumbwaved dev\n")
	}
	if got := formatVersion("thumbwaved", "0.1.0"); got != "thumbwaved 0.1.0\n" {
		t.Fatalf("formatVersion 0.1.0 = %q, want %q", got, "thumbwaved 0.1.0\n")
	}
}
