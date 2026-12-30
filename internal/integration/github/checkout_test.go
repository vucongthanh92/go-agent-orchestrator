package github

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
)

const checkoutToken = "synthetic-read-token"

type sourceFile struct{ mode, name, content string }

// fakeSource serves one commit in the shape GitHub uses.
type fakeSource struct {
	commit, tree        string
	commitReply         string
	treeReply           string
	compareReply        string
	listed, archived    []sourceFile
	truncated           bool
	location            string
	failPath            string
	failStatus          int
	installationRequest string
	calls               []string
	leaked              bool
}

func newFakeSource() *fakeSource {
	files := []sourceFile{
		{"100644", "go.mod", "module example.test/fixture\n"},
		{"100644", "internal/empty.go", ""},
		{"100755", "scripts/run.sh", "#!/bin/sh\n"},
		{"120000", "docs/latest", "../go.mod"},
	}
	commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	return &fakeSource{commit: commit, tree: tree, commitReply: commit, treeReply: tree, compareReply: commit, listed: files, archived: slices.Clone(files),
		location: "https://codeload.github.com/fixture/public/legacy.tar.gz/" + commit + "?token=temporary-archive-token"}
}

func gitBlob(content string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(content), content)))
	return hex.EncodeToString(sum[:])
}

func (f *fakeSource) archive() []byte {
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	w := tar.NewWriter(zip)
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	check(w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": f.commit}}))
	check(w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "fixture-public-aaaaaaa/", Mode: 0775}))
	for _, file := range f.archived {
		header := &tar.Header{Name: "fixture-public-aaaaaaa/" + file.name, Mode: 0664, Typeflag: tar.TypeReg, Size: int64(len(file.content))}
		if file.mode == "120000" {
			header.Typeflag, header.Size, header.Linkname = tar.TypeSymlink, 0, file.content
		}
		check(w.WriteHeader(header))
		if header.Typeflag == tar.TypeReg {
			_, err := w.Write([]byte(file.content))
			check(err)
		}
	}
	check(w.Close())
	check(zip.Close())
	return out.Bytes()
}

func (f *fakeSource) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, r.URL.Host+r.URL.Path)
	reply := func(status int, body []byte, header http.Header) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	if r.URL.Host != "api.github.com" && r.Header.Get("Authorization") != "" {
		f.leaked = true
	}
	if f.failPath != "" && strings.Contains(r.URL.Path, f.failPath) {
		return reply(f.failStatus, nil, http.Header{"Retry-After": {"60"}})
	}
	repository := `{"id":701,"full_name":"fixture/public","html_url":"https://github.com/fixture/public","default_branch":"main"}`
	value := any(nil)
	repo := "/repos/fixture/public"
	switch r.URL.Host + r.URL.Path {
	case "api.github.com/repositories/701":
		return reply(200, []byte(repository), http.Header{})
	case "api.github.com/app/installations/91/access_tokens":
		body, _ := io.ReadAll(r.Body)
		f.installationRequest = string(body)
		return reply(201, []byte(fmt.Sprintf(`{"token":%q,"expires_at":%q,"permissions":{"contents":"read","metadata":"read"}}`, checkoutToken, time.Now().Add(time.Hour).Format(time.RFC3339))), http.Header{})
	case "api.github.com/installation/repositories":
		return reply(200, []byte(`{"total_count":1,"repositories":[`+repository+`]}`), http.Header{})
	case "api.github.com" + repo + "/compare/" + f.commit + "...refs/heads/main":
		value = map[string]any{"status": "ahead", "merge_base_commit": map[string]string{"sha": f.compareReply}}
	case "api.github.com" + repo + "/git/commits/" + f.commit:
		value = map[string]any{"sha": f.commitReply, "tree": map[string]string{"sha": f.tree}}
	case "api.github.com" + repo + "/git/trees/" + f.tree:
		entries := []map[string]any{}
		for _, file := range f.listed {
			entries = append(entries, map[string]any{"path": file.name, "mode": file.mode, "sha": gitBlob(file.content), "size": len(file.content)})
		}
		value = map[string]any{"sha": f.treeReply, "truncated": f.truncated, "tree": entries}
	case "api.github.com" + repo + "/tarball/" + f.commit:
		return reply(302, nil, http.Header{"Location": {f.location}})
	case "codeload.github.com/fixture/public/legacy.tar.gz/" + f.commit:
		return reply(200, f.archive(), http.Header{})
	default:
		return nil, fmt.Errorf("unexpected request")
	}
	if r.Header.Get("Authorization") != "Bearer "+checkoutToken {
		return reply(401, nil, http.Header{})
	}
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return reply(200, body, http.Header{})
}

func (f *fakeSource) request() checkout.Request {
	return checkout.Request{RepositoryID: 701, Branch: "main", CommitSHA: f.commit, MaxFiles: 10, MaxBytes: 1 << 20}
}

func TestCheckoutExportsPinnedCommit(t *testing.T) {
	source := newFakeSource()
	workspace, err := (OAuth{Transport: source}).Checkout(t.Context(), checkoutToken, source.request())
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Files) != 3 || string(workspace.Files["go.mod"]) != "module example.test/fixture\n" || workspace.CommitSHA != source.commit || workspace.TreeSHA != source.tree {
		t.Fatal("unexpected workspace", workspace)
	}
	if !slices.Equal(workspace.Executables, []string{"scripts/run.sh"}) || !slices.Equal(workspace.OmittedLinks, []string{"docs/latest"}) {
		t.Fatal("modes not recorded", workspace.Executables, workspace.OmittedLinks)
	}
	raw, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if source.leaked || strings.Contains(string(raw), "token") {
		t.Fatal("credential left the GitHub adapter")
	}

	// The read App returns the same bytes and digest with a one-repository grant.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	app := newFakeSource()
	reader, err := NewRepositoryReader("synthetic-app", pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), app)
	if err != nil {
		t.Fatal(err)
	}
	private, err := reader.Checkout(t.Context(), 91, app.request())
	if err != nil {
		t.Fatal(err)
	}
	if private.Digest != workspace.Digest || workspace.Digest == "" || app.leaked || !strings.Contains(app.installationRequest, `"repository_ids":[701]`) {
		t.Fatal("App checkout differs or grant is too wide")
	}
	app.failPath, app.failStatus = "/access_tokens", 404
	if _, err := reader.Checkout(t.Context(), 91, app.request()); !errors.Is(err, checkout.ErrAccess) {
		t.Fatal("revoked installation accepted", err)
	}

	// A changed mode is a changed workspace.
	source.listed[2].mode = "100644"
	changed, err := (OAuth{Transport: source}).Checkout(t.Context(), checkoutToken, source.request())
	if err != nil || changed.Digest == workspace.Digest {
		t.Fatal("mode change kept the digest", err)
	}
}

func TestCheckoutFailsClosed(t *testing.T) {
	both := func(file sourceFile) func(*fakeSource, *checkout.Request) {
		return func(f *fakeSource, _ *checkout.Request) {
			f.listed, f.archived = append(f.listed, file), append(f.archived, file)
		}
	}
	other := strings.Repeat("c", 40)
	for _, tc := range []struct {
		name       string
		mutate     func(*fakeSource, *checkout.Request)
		want       error
		reason     string
		downloaded bool
	}{
		{"commit outside branch", func(f *fakeSource, _ *checkout.Request) { f.compareReply = other }, ErrCommitUnverified, "", false},
		{"short commit", func(_ *fakeSource, r *checkout.Request) { r.CommitSHA = "aaaaaaa" }, ErrCommitUnverified, "", false},
		{"other commit returned", func(f *fakeSource, _ *checkout.Request) { f.commitReply = other }, ErrCommitUnverified, "", false},
		{"other tree returned", func(f *fakeSource, _ *checkout.Request) { f.treeReply = other }, ErrCommitUnverified, "", false},
		{"truncated tree", func(f *fakeSource, _ *checkout.Request) { f.truncated = true }, checkout.ErrRejected, "file list is too large", false},
		{"too many files", func(_ *fakeSource, r *checkout.Request) { r.MaxFiles = 2 }, checkout.ErrRejected, "3 files exceed the limit of 2", false},
		{"too many bytes", func(_ *fakeSource, r *checkout.Request) { r.MaxBytes = 30 }, checkout.ErrRejected, "limit of 30 bytes", false},
		{"submodule", func(f *fakeSource, _ *checkout.Request) {
			f.listed = append(f.listed, sourceFile{"160000", "vendor/lib", ""})
		}, checkout.ErrRejected, `submodule "vendor/lib"`, false},
		{"unknown mode", both(sourceFile{"100600", "odd", "x"}), checkout.ErrRejected, "unsupported mode", false},
		{"parent path", both(sourceFile{"100644", "../outside", "x"}), checkout.ErrRejected, "not allowed", false},
		{"Git metadata", both(sourceFile{"100644", "nested/.git/config", "x"}), checkout.ErrRejected, "not allowed", false},
		{"environment file", both(sourceFile{"100644", ".env", "x"}), checkout.ErrRejected, `".env"`, false},
		{"duplicate path", both(sourceFile{"100644", "go.mod", "x"}), checkout.ErrRejected, "listed twice", false},
		{"LFS pointer", both(sourceFile{"100644", "data.bin", "version https://git-lfs.github.com/spec/v1\noid sha256:0\n"}), checkout.ErrRejected, "Git LFS", true},
		{"parent link", both(sourceFile{"120000", "docs/up", "../../outside"}), checkout.ErrRejected, `link "docs/up"`, true},
		{"absolute link", both(sourceFile{"120000", "passwd", "/etc/passwd"}), checkout.ErrRejected, `link "passwd"`, true},
		{"changed content", func(f *fakeSource, _ *checkout.Request) { f.archived[2].content = "#!/bin/no\n" }, checkout.ErrRejected, "differs from the commit", true},
		{"changed size", func(f *fakeSource, _ *checkout.Request) { f.archived[0].content = "module other\n" }, checkout.ErrRejected, "differs from the commit", true},
		{"link became file", func(f *fakeSource, _ *checkout.Request) { f.archived[3].mode = "100644" }, checkout.ErrRejected, "differs from the commit", true},
		{"missing file", func(f *fakeSource, _ *checkout.Request) { f.archived = f.archived[1:] }, checkout.ErrRejected, "export-ignore", true},
		{"extra file", func(f *fakeSource, _ *checkout.Request) {
			f.archived = append(f.archived, sourceFile{"100644", "extra", "x"})
		}, checkout.ErrRejected, "unexpected path", true},
		{"repeated file", func(f *fakeSource, _ *checkout.Request) { f.archived = append(f.archived, f.archived[0]) }, checkout.ErrRejected, "unexpected path", true},
		{"foreign redirect", func(f *fakeSource, _ *checkout.Request) { f.location = "https://evil.invalid/a" }, checkout.ErrAccess, "", false},
		{"plain redirect", func(f *fakeSource, _ *checkout.Request) { f.location = "http://codeload.github.com/a" }, checkout.ErrAccess, "", false},
		{"repository gone", func(f *fakeSource, _ *checkout.Request) { f.failPath, f.failStatus = "/repositories/", 404 }, checkout.ErrAccess, "", false},
		{"access lost before files", func(f *fakeSource, _ *checkout.Request) { f.failPath, f.failStatus = "/tarball/", 404 }, checkout.ErrAccess, "", false},
		{"second redirect", func(f *fakeSource, _ *checkout.Request) { f.failPath, f.failStatus = "/legacy.tar.gz/", 302 }, checkout.ErrAccess, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := newFakeSource()
			request := source.request()
			tc.mutate(source, &request)
			workspace, err := (OAuth{Transport: source}).Checkout(t.Context(), checkoutToken, request)
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v", err)
			}
			if workspace.Files != nil || source.leaked || strings.Contains(err.Error(), "token") {
				t.Fatal("refusal returned files or a credential")
			}
			downloaded := slices.ContainsFunc(source.calls, func(call string) bool { return strings.HasPrefix(call, "codeload.github.com") })
			if downloaded != tc.downloaded {
				t.Fatalf("archive downloaded=%v", downloaded)
			}
		})
	}
}

func TestCheckoutStopsOversizedArchive(t *testing.T) {
	// A small download that unpacks far beyond the listed size.
	source := newFakeSource()
	source.archived = append([]sourceFile{{"100644", "bomb", strings.Repeat("0", 32<<20)}}, source.archived...)
	if _, err := (OAuth{Transport: source}).Checkout(t.Context(), checkoutToken, source.request()); !errors.Is(err, checkout.ErrRejected) {
		t.Fatal(err)
	}
	client := OAuth{Transport: oauthTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("12345"))}, nil
	})}
	if _, _, err := client.read(t.Context(), call{method: "GET", endpoint: "https://codeload.github.com/x", status: 200, limit: 4, timeout: time.Second}); !errors.Is(err, errResponseTooLarge) {
		t.Fatal("download limit ignored", err)
	}
}
