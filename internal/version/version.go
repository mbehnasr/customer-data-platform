// Package version exposes build metadata, overridden at link time via -ldflags.
package version

// Version is the build version. Override with:
//
//	go build -ldflags "-X github.com/mbehnasr/customer-data-platform/internal/version.Version=$(git describe)"
var Version = "dev"
