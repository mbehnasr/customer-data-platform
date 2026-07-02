// Package migrations embeds the goose SQL migrations so services can apply them on
// startup without shipping the raw files alongside the binary.
package migrations

import "embed"

// FS holds the embedded goose migration SQL files.
//
//go:embed *.sql
var FS embed.FS
