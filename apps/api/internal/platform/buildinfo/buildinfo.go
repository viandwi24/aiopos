// Package buildinfo holds values injected at build time with -ldflags.
// /health returns them so every running instance says exactly what it is.
package buildinfo

var (
	Version = "dev"
	Commit  = "unknown"
)
