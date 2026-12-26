//go:build !webassets

package webassets

import "io/fs"

// Files keeps the ordinary Go/API build independent of Node and generated files.
func Files() (fs.FS, error) { return nil, ErrNotBuilt }
