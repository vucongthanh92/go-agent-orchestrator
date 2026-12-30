// Package checkout turns the pinned commit of a linked repository into a
// bounded set of files. It never runs repository code.
package checkout

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

var (
	// ErrRejected wraps a reason that is safe to show the owner.
	ErrRejected = errors.New("repository cannot be checked out")
	// ErrAccess means GitHub did not serve the source with the saved access.
	ErrAccess = errors.New("repository source is unavailable")
)

const lfsPointer = "version https://git-lfs.github.com/spec/"

// Request names one commit and the limits its files must fit.
type Request struct {
	RepositoryID int64
	Branch       string
	CommitSHA    string
	MaxFiles     int
	MaxBytes     int64
}

// Entry is one item of a recursive Git tree.
type Entry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

// Workspace holds verified regular files. Links inside the repository are
// listed but not exported.
type Workspace struct {
	RepositoryID int64
	CommitSHA    string
	TreeSHA      string
	Files        map[string][]byte
	Executables  []string
	OmittedLinks []string
	Digest       string
}

// Tree is a checked listing. Only CheckTree creates a usable value.
type Tree struct {
	request Request
	sha     string
	entries map[string]Entry
	bytes   int64
}

// CheckTree refuses unsupported content before any file is downloaded.
func CheckTree(request Request, treeSHA string, listing []Entry) (Tree, error) {
	tree := Tree{request: request, sha: treeSHA, entries: map[string]Entry{}}
	files, nodes := 0, 0
	for _, entry := range listing {
		if entry.Mode == "160000" {
			return Tree{}, Reject("submodule %q is not supported", entry.Path)
		}
		if !sandbox.SafePath(entry.Path) {
			return Tree{}, Reject("path %q is not allowed in a workspace", entry.Path)
		}
		if _, exists := tree.entries[entry.Path]; exists {
			return Tree{}, Reject("path %q is listed twice", entry.Path)
		}
		switch entry.Mode {
		case "040000":
			nodes++
			continue
		case "120000":
		case "100644", "100755":
			files++
			nodes++
		default:
			return Tree{}, Reject("path %q has unsupported mode %q", entry.Path, entry.Mode)
		}
		// Checked one by one, so the sum cannot overflow.
		if entry.Size < 0 || entry.Size > request.MaxBytes || tree.bytes+entry.Size > request.MaxBytes {
			return Tree{}, Reject("files are larger than the limit of %d bytes", request.MaxBytes)
		}
		tree.bytes += entry.Size
		tree.entries[entry.Path] = entry
	}
	if files > request.MaxFiles {
		return Tree{}, Reject("%d files exceed the limit of %d", files, request.MaxFiles)
	}
	if nodes > sandbox.MaxEntries {
		return Tree{}, Reject("%d files and directories exceed the sandbox limit of %d", nodes, sandbox.MaxEntries)
	}
	if files == 0 {
		return Tree{}, Reject("the commit has no files")
	}
	return tree, nil
}

// MaxArchive bounds the download and its unpacked form, including tar headers.
func (t Tree) MaxArchive() int64 {
	return t.bytes + int64(len(t.entries)+sandbox.MaxEntries)*2048 + 1<<20
}

// Unpack accepts only an archive that matches every Git object in the tree.
func (t Tree) Unpack(archive []byte) (Workspace, error) {
	result := Workspace{RepositoryID: t.request.RepositoryID, CommitSHA: t.request.CommitSHA, TreeSHA: t.sha, Files: map[string][]byte{}, Executables: []string{}, OmittedLinks: []string{}}
	compressed, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return Workspace{}, Reject("the source archive is not readable")
	}
	defer compressed.Close()
	reader := tar.NewReader(io.LimitReader(compressed, t.MaxArchive()))
	seen := map[string]bool{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Workspace{}, Reject("the source archive is incomplete or too large")
		}
		if header.Typeflag == tar.TypeXGlobalHeader || header.Typeflag == tar.TypeDir {
			continue
		}
		_, name, _ := strings.Cut(header.Name, "/") // GitHub adds one root directory.
		entry, listed := t.entries[name]
		if !listed || seen[name] {
			return Workspace{}, Reject("the source archive has unexpected path %q", name)
		}
		seen[name] = true
		var content []byte
		switch {
		case header.Typeflag == tar.TypeSymlink && entry.Mode == "120000":
			content = []byte(header.Linkname)
		case header.Typeflag == tar.TypeReg && entry.Mode != "120000" && header.Size == entry.Size:
			if content, err = io.ReadAll(reader); err != nil {
				return Workspace{}, Reject("the source archive is incomplete or too large")
			}
		default:
			return Workspace{}, differs(name)
		}
		if blobSHA(content) != entry.SHA {
			return Workspace{}, differs(name)
		}
		if entry.Mode == "120000" {
			if escapes(name, header.Linkname) {
				return Workspace{}, Reject("link %q points outside the repository", name)
			}
			result.OmittedLinks = append(result.OmittedLinks, name)
			continue
		}
		if bytes.HasPrefix(content, []byte(lfsPointer)) {
			return Workspace{}, Reject("file %q is stored in Git LFS, which is not supported", name)
		}
		if entry.Mode == "100755" {
			result.Executables = append(result.Executables, name)
		}
		result.Files[name] = content
	}
	for name := range t.entries {
		if !seen[name] {
			return Workspace{}, differs(name)
		}
	}
	sort.Strings(result.Executables)
	sort.Strings(result.OmittedLinks)
	result.Digest, err = result.digest()
	return result, err
}

// Reject builds an owner-visible refusal.
func Reject(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRejected, fmt.Sprintf(format, args...))
}

func differs(name string) error {
	return Reject("file %q differs from the commit; export-ignore, export-subst and line-ending attributes are not supported", name)
}

func escapes(link, target string) bool {
	resolved := path.Join(path.Dir(link), target)
	return target == "" || path.IsAbs(target) || resolved == ".." || strings.HasPrefix(resolved, "../")
}

// blobSHA is the Git object ID. It proves equality with the listed tree; the
// workspace digest uses SHA-256.
func blobSHA(content []byte) string {
	hash := sha1.New()
	fmt.Fprintf(hash, "blob %d\x00", len(content))
	hash.Write(content)
	return hex.EncodeToString(hash.Sum(nil))
}

// WithCandidateFiles seals an owned snapshot derived from a verified checkout.
// The caller must enforce edit scope before constructing the candidate.
func (w Workspace) WithCandidateFiles(files map[string][]byte) (Workspace, error) {
	if !w.VerifyDigest() {
		return Workspace{}, ErrRejected
	}
	w.Files = make(map[string][]byte, len(files))
	for name, data := range files {
		if !sandbox.SafePath(name) {
			return Workspace{}, ErrRejected
		}
		w.Files[name] = slices.Clone(data)
	}
	w.Executables = slices.Clone(w.Executables)
	w.OmittedLinks = slices.Clone(w.OmittedLinks)
	var err error
	w.Digest, err = w.digest()
	return w, err
}

// VerifyDigest checks that the exported files still match the checkout snapshot.
func (w Workspace) VerifyDigest() bool {
	sum, err := w.digest()
	return err == nil && sum == w.Digest
}

func (w Workspace) digest() (string, error) {
	files := make(map[string]string, len(w.Files))
	for name, content := range w.Files {
		sum := sha256.Sum256(content)
		files[name] = hex.EncodeToString(sum[:])
	}
	// JSON object keys are sorted, so equal workspaces have equal digests.
	raw, err := json.Marshal(map[string]any{"repository_id": w.RepositoryID, "commit": w.CommitSHA, "tree": w.TreeSHA, "files": files, "executables": w.Executables, "omitted_links": w.OmittedLinks})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
