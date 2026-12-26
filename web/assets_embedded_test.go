//go:build webassets

package webassets

import (
	"io/fs"
	"strings"
	"testing"
)

func TestBuiltBundleIsEmbedded(t *testing.T) {
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil || !strings.Contains(string(index), "/assets/") {
		t.Fatal("missing built index", err)
	}
	if strings.Contains(string(index), "/src/main.tsx") {
		t.Fatal("development entry embedded")
	}
	for _, path := range []string{"licenses/fonts.txt", "favicon.svg"} {
		if _, err := fs.Stat(files, path); err != nil {
			t.Fatal(path, err)
		}
	}
}
