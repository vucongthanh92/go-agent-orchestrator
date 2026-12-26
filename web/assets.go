// Package webassets exposes the optional, locally built frontend bundle.
package webassets

import "errors"

var ErrNotBuilt = errors.New("web assets are not embedded; run npm ci and npm run build in web/, then build Go with -tags webassets")
