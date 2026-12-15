package main

import "fmt"

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func formatVersion(bin, ver string) string {
	return fmt.Sprintf("%s %s\n", bin, ver)
}
