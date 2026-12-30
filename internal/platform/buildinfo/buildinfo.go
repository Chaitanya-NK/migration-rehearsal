// Package buildinfo exposes the version stamped into each binary at build time.
package buildinfo

// Set with -ldflags "-X .../buildinfo.Version=v1.2.3" (see deploy/docker/go.Dockerfile). Jenkins
// supplies all four for a release; a local build only has Version "dev".
var (
	Version = "dev"
	Commit  = "" // the full Git commit
	Build   = "" // the number of the Production run that built it
	BuiltAt = "" // when it was built, UTC, ISO 8601
)
