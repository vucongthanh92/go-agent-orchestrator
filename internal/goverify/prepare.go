package goverify

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

var ErrDependency = errors.New("missing, unpinned or invalid Go module dependency")
var ErrManifest = errors.New("unsupported Go module manifest or toolchain")

const reserved = ".gao-verifier"
const maxExpanded = 64 << 20

var proxyComponent = regexp.MustCompile(`^[A-Za-z0-9._+~-]+$`)

type Prepared struct {
	workspaceDigest string
	profileDigest   string
	Digest          string
	files           map[string][]byte
}

type Preparer struct {
	GoBinary string
	Mirror   string // trusted local GOPROXY-format directory
}

// Prepare reads the pinned manifests and a trusted mirror. It never executes
// repository code and uses neither the network nor ambient Go credentials.
func (p Preparer) Prepare(ctx context.Context, profile execution.Profile, workspace checkout.Workspace) (Prepared, error) {
	if !workspace.VerifyDigest() || workspace.RepositoryID != profile.RepositoryID || !filepath.IsAbs(p.GoBinary) {
		return Prepared{}, fmt.Errorf("%w: checkout digest or Go binary", ErrManifest)
	}
	checked, err := execution.New(profile.RepositoryID, profile.TargetBranch, profile.Settings)
	if err != nil || checked.SchemaVersion != profile.SchemaVersion {
		return Prepared{}, fmt.Errorf("%w: profile version or settings", ErrManifest)
	}
	mod, ok := workspace.Files[path.Join(profile.ModuleDir, "go.mod")]
	if !ok {
		return Prepared{}, ErrManifest
	}
	sum := workspace.Files[path.Join(profile.ModuleDir, "go.sum")]
	for name := range workspace.Files {
		if path.Base(name) == "go.mod" && name != path.Join(profile.ModuleDir, "go.mod") {
			return Prepared{}, ErrManifest
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "gao-go-prepare-")
	if err != nil {
		return Prepared{}, err
	}
	defer os.RemoveAll(dir)
	tmpDir := filepath.Join(dir, "tmp")
	if err := os.Mkdir(tmpDir, 0700); err != nil {
		return Prepared{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), mod, 0600); err != nil {
		return Prepared{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0600); err != nil {
		return Prepared{}, err
	}
	proxyDir := filepath.Join(dir, "proxy")
	proxyURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(proxyDir)}).String()
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, p.GoBinary, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + tmpDir, "GOMODCACHE=" + filepath.Join(dir, "modules"), "GOCACHE=" + filepath.Join(dir, "cache"), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GONOPROXY=none", "GOSUMDB=off", "GOPROXY=" + proxyURL, "GOFLAGS="}
		return cmd.Output()
	}
	version, err := run("env", "GOVERSION")
	if err != nil || strings.TrimSpace(string(version)) != "go"+profile.GoVersion {
		return Prepared{}, errors.Join(fmt.Errorf("%w: Go version mismatch", ErrManifest), ctx.Err())
	}
	var manifest struct {
		Module  *struct{ Path string }
		Replace []json.RawMessage
	}
	raw, err := run("mod", "edit", "-json")
	if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.Module == nil || len(manifest.Replace) > 0 {
		return Prepared{}, errors.Join(fmt.Errorf("%w: malformed go.mod or replace directive", ErrManifest), ctx.Err())
	}
	files, err := stageMirror(p.Mirror, proxyDir, sum)
	if err != nil {
		return Prepared{}, err
	}
	if _, err := run("mod", "download", "all"); err != nil {
		return Prepared{}, errors.Join(ErrDependency, ctx.Err())
	}
	currentMod, modErr := os.ReadFile(filepath.Join(dir, "go.mod"))
	currentSum, sumErr := os.ReadFile(filepath.Join(dir, "go.sum"))
	if modErr != nil || sumErr != nil || !bytes.Equal(currentMod, mod) || !bytes.Equal(currentSum, sum) {
		return Prepared{}, ErrDependency
	}
	digest, err := filesDigest(files)
	return Prepared{Digest: digest, files: files, workspaceDigest: workspace.Digest, profileDigest: hashProfile(profile)}, err
}

func stageMirror(mirror, dst string, sums []byte) (map[string][]byte, error) {
	files := map[string][]byte{}
	if len(bytes.TrimSpace(sums)) == 0 {
		return files, nil
	}
	if !filepath.IsAbs(mirror) {
		return nil, ErrDependency
	}
	root, err := os.OpenRoot(mirror)
	if err != nil {
		return nil, ErrDependency
	}
	defer root.Close()
	remaining, expanded := int64(sandbox.MaxInputBytes), uint64(0)
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 || !strings.HasPrefix(fields[2], "h1:") {
			return nil, ErrDependency
		}
		version, modOnly := strings.CutSuffix(fields[1], "/go.mod")
		parts := strings.Split(fields[0], "/")
		for _, part := range append(parts, version) {
			if !proxyComponent.MatchString(part) || part == "." || part == ".." || len(part) > 180 {
				return nil, ErrDependency
			}
		}
		base := escapeProxy(fields[0]) + "/@v/" + escapeProxy(version)
		extensions := []string{".mod"}
		if !modOnly {
			extensions = []string{".mod", ".info", ".zip"}
		}
		for _, extension := range extensions {
			name := base + extension
			if _, ok := files[name]; ok {
				continue
			}
			if !sandbox.SafePath(name) || len(files) >= sandbox.MaxEntries {
				return nil, ErrDependency
			}
			info, err := root.Stat(name)
			if err != nil || !info.Mode().IsRegular() || info.Size() > remaining {
				return nil, ErrDependency
			}
			f, err := root.Open(name)
			if err != nil {
				return nil, ErrDependency
			}
			data, readErr := io.ReadAll(io.LimitReader(f, remaining+1))
			f.Close()
			if readErr != nil || int64(len(data)) > remaining {
				return nil, ErrDependency
			}
			if extension == ".zip" {
				z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					return nil, ErrDependency
				}
				for _, entry := range z.File {
					if entry.UncompressedSize64 > maxExpanded-expanded {
						return nil, ErrDependency
					}
					expanded += entry.UncompressedSize64
				}
			}
			remaining -= int64(len(data))
			files[name] = data
			target := filepath.Join(dst, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return nil, err
			}
			if err := os.WriteFile(target, data, 0600); err != nil {
				return nil, err
			}
		}
	}
	return files, nil
}

func escapeProxy(s string) string {
	var escaped strings.Builder
	for _, r := range s {
		if 'A' <= r && r <= 'Z' {
			escaped.WriteByte('!')
			r += 'a' - 'A'
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}

func filesDigest(files map[string][]byte) (string, error) {
	raw, err := json.Marshal(files)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), err
}

func hashProfile(profile execution.Profile) string {
	raw, _ := json.Marshal(profile)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
