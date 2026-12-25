package sandbox

import (
	"archive/tar"
	"bytes"
	"testing"
)

func TestArchiveBoundary(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "a/../b", "a\\b", ".env", ".git/config", "x/.ssh/key", "credentials", "a\x00b"} {
		t.Run(name, func(t *testing.T) {
			if _, err := pack(map[string][]byte{name: []byte("fixture")}, false); err == nil {
				t.Fatal("unsafe input accepted")
			}
		})
	}
	for _, kind := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeFifo, tar.TypeChar} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		if err := w.WriteHeader(&tar.Header{Name: "link", Typeflag: kind, Linkname: "/etc/passwd"}); err != nil {
			t.Fatal(err)
		}
		w.Close()
		if _, err := unpack(buf.Bytes()); err == nil {
			t.Fatalf("special file %d accepted", kind)
		}
	}
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for range 2 {
		w.WriteHeader(&tar.Header{Name: "same", Mode: 0600, Typeflag: tar.TypeReg})
	}
	w.Close()
	if _, err := unpack(buf.Bytes()); err == nil {
		t.Fatal("duplicate output accepted")
	}
	encoded, err := pack(map[string][]byte{"internal/credit.go": []byte("fixture")}, false)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := unpack(encoded)
	if err != nil || string(decoded["internal/credit.go"]) != "fixture" {
		t.Fatal("archive roundtrip failed", err)
	}
}
