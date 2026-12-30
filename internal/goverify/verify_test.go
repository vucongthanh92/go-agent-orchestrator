//go:build darwin || linux

package goverify

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
)

func exported(t *testing.T, files map[string][]byte) checkout.Workspace {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tarball := tar.NewWriter(gz)
	var entries []checkout.Entry
	for name, body := range files {
		hash := sha1.New()
		fmt.Fprintf(hash, "blob %d\x00", len(body))
		hash.Write(body)
		entries = append(entries, checkout.Entry{Path: name, Mode: "100644", SHA: fmt.Sprintf("%x", hash.Sum(nil)), Size: int64(len(body))})
		if err := tarball.WriteHeader(&tar.Header{Name: "tree/" + name, Mode: 0600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarball.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	tree, err := checkout.CheckTree(checkout.Request{RepositoryID: 1, CommitSHA: strings.Repeat("a", 40), MaxFiles: 10, MaxBytes: 1 << 20}, strings.Repeat("b", 40), entries)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := tree.Unpack(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func fixtureMirror(t *testing.T) (mirror, sums string) {
	t.Helper()
	mirror = t.TempDir()
	const module = "example.com/dummy"
	const version = "v1.0.0"
	mod := []byte("module " + module + "\n\ngo 1.22\n")
	dest := filepath.Join(mirror, module, "@v")
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{module + "@" + version + "/go.mod": mod, module + "@" + version + "/dummy.go": []byte("package dummy\nconst Answer = 42\n")}
	var archive bytes.Buffer
	output := zip.NewWriter(&archive)
	for name, body := range entries {
		w, err := output.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	for ext, data := range map[string][]byte{".mod": mod, ".info": []byte(`{"Version":"v1.0.0","Time":"2020-01-01T00:00:00Z"}`), ".zip": archive.Bytes()} {
		if err := os.WriteFile(filepath.Join(dest, version+ext), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	digest := func(files map[string][]byte) string {
		var names []string
		for name := range files {
			names = append(names, name)
		}
		sort.Strings(names)
		hash := sha256.New()
		for _, name := range names {
			fmt.Fprintf(hash, "%x  %s\n", sha256.Sum256(files[name]), name)
		}
		return "h1:" + base64.StdEncoding.EncodeToString(hash.Sum(nil))
	}
	return mirror, fmt.Sprintf("%s %s %s\n%s %s/go.mod %s\n", module, version, digest(entries), module, version, digest(map[string][]byte{"go.mod": mod}))
}

func profileFixture(t *testing.T, dir, image string) execution.Profile {
	t.Helper()
	settings := execution.Default()
	settings.GoVersion = strings.TrimPrefix(runtime.Version(), "go")
	settings.ModuleDir = dir
	settings.AllowedPaths = []string{dir}
	settings.VerifierImage = image
	settings.Checks = [][]string{{"go", "test", "./..."}}
	profile, err := execution.New(1, "main", settings)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestPreparePinnedDependencies(t *testing.T) {
	mirror, sums := fixtureMirror(t)
	binary := filepath.Join(runtime.GOROOT(), "bin", "go")
	profile := profileFixture(t, "nested", "")
	mod := []byte("module example.com/subject\n\ngo 1.22\n\nrequire example.com/dummy v1.0.0\n")
	workspace := exported(t, map[string][]byte{"nested/go.mod": mod, "nested/go.sum": []byte(sums), "nested/code.go": []byte("untrusted content deliberately never executed")})
	prepare := Preparer{GoBinary: binary, Mirror: mirror}
	result, err := prepare.Prepare(t.Context(), profile, workspace)
	if err != nil || result.Digest == "" || len(result.files) != 3 {
		t.Fatalf("prepare failed: %v", err)
	}
	again, err := prepare.Prepare(t.Context(), profile, workspace)
	if err != nil || again.Digest != result.Digest {
		t.Fatalf("prepare digest not reproducible: %v", err)
	}
	unpinned := exported(t, map[string][]byte{"nested/go.mod": mod})
	if _, err := prepare.Prepare(t.Context(), profile, unpinned); err == nil {
		t.Fatal("accepted missing dependency")
	}
	replaced := exported(t, map[string][]byte{"nested/go.mod": append(append([]byte{}, mod...), []byte("\nreplace example.com/dummy => ../elsewhere\n")...)})
	if _, err := prepare.Prepare(t.Context(), profile, replaced); err == nil {
		t.Fatal("accepted local replacement")
	}
	tampered := strings.Replace(sums, "h1:", "h1:A", 1)
	bad := exported(t, map[string][]byte{"nested/go.mod": mod, "nested/go.sum": []byte(tampered)})
	if _, err := prepare.Prepare(t.Context(), profile, bad); err == nil {
		t.Fatal("accepted changed checksum")
	}
}

func TestDockerGoVerifier(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("set GAO_VERIFIER_TEST_IMAGE to a local verifier image ID")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	mirror, sums := fixtureMirror(t)
	for _, tc := range []struct {
		name, dir, code, test     string
		status                    Status
		dependency, discardMirror bool
	}{
		{"root", ".", "package subject\n", "package subject\nimport \"testing\"\nfunc TestPass(t *testing.T) {}\n", Passed, false, false},
		{"nested", "service", "package subject\nimport \"example.com/dummy\"\nconst Answer=dummy.Answer\n", "package subject\nimport \"testing\"\nfunc TestPass(t *testing.T) { if Answer!=42 { t.Fatal(Answer) } }\n", Passed, true, false},
		{"test_failure", ".", "package subject\n", "package subject\nimport \"testing\"\nfunc TestFail(t *testing.T) { t.Fatal(\"fixture\") }\n", TestFailed, false, false},
		{"build_failure", ".", "package subject\nvar _ = missing\n", "", BuildFailed, false, false},
		{"missing_module", "service", "package subject\nimport _ \"example.com/dummy\"\n", "", MissingDependency, true, true},
		{"timeout", ".", "package subject\n", "package subject\nimport (\"testing\"; \"time\")\nfunc TestWait(t *testing.T) { time.Sleep(time.Hour) }\n", TimedOut, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := profileFixture(t, tc.dir, image)
			if tc.status == TimedOut {
				profile.Limits.CheckTimeoutSeconds = 10
			}
			mod := "module example.com/subject\n\ngo 1.22\n"
			files := map[string][]byte{path.Join(tc.dir, "subject.go"): []byte(tc.code)}
			if tc.test != "" {
				files[path.Join(tc.dir, "subject_test.go")] = []byte(tc.test)
			}
			if tc.dependency {
				mod += "\nrequire example.com/dummy v1.0.0\n"
				files[path.Join(tc.dir, "go.sum")] = []byte(sums)
			}
			files[path.Join(tc.dir, "go.mod")] = []byte(mod)
			workspace := exported(t, files)
			artifact, err := (Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go"), Mirror: mirror}).Prepare(t.Context(), profile, workspace)
			if err != nil {
				t.Fatal(err)
			}
			if tc.discardMirror {
				artifact.files = nil
				artifact.Digest, _ = filesDigest(artifact.files)
			}
			root := t.TempDir()
			if err := os.Chmod(root, 0700); err != nil {
				t.Fatal(err)
			}
			result, err := (Verifier{JournalDir: root, DockerBinary: docker}).Run(t.Context(), profile, workspace, artifact)
			if err != nil || len(result) != 1 || !result[0].Stopped || result[0].Status != tc.status {
				t.Fatalf("expected %s with confirmed stop, got %+v (%v)", tc.status, result, err)
			}
		})
	}
}
