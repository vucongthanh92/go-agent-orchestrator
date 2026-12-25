// Package migrations embeds the reviewed, versioned SQL shipped with a binary.
package migrations

import "embed"

// Up contains only forward migrations; startup never rolls back data.
//
//go:embed *.up.sql
var Up embed.FS
