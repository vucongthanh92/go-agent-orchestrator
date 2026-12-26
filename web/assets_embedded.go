//go:build webassets

package webassets

import (
	"embed"
	"io/fs"
)

//go:embed dist
var bundle embed.FS

func Files() (fs.FS, error) { return fs.Sub(bundle, "dist") }
