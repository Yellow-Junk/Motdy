// Package buildinfo exposes build metadata injected at link time.
//
// The variables are populated via -ldflags -X, e.g.:
//
//	-X motdy/internal/buildinfo.Version=v1.0.0
package buildinfo

// Build metadata, populated via -ldflags -X during release builds.
var (
	Version   = "dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)
