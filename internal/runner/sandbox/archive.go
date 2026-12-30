package sandbox

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
)

const maxArchive = 16 << 20
const maxFiles = 2048

// MaxEntries counts files and directories. MaxInputBytes is the largest input
// that still leaves room for a changed workspace.
const (
	MaxEntries    = maxFiles
	MaxInputBytes = maxArchive / 2
)

// SafePath reports whether a workspace may contain this file.
func SafePath(name string) bool { return safePath(name) }

func safePath(name string) bool {
	if name == "" || len(name) > 512 || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		switch strings.ToLower(part) {
		case ".git", ".ssh", ".aws", ".env", "credentials", "auth.json":
			return false
		}
	}
	return true
}

func pack(files map[string][]byte, base bool) ([]byte, error) {
	if len(files) > maxFiles {
		return nil, ErrOutputLimit
	}
	names := make([]string, 0, len(files))
	total := 0
	for name, data := range files {
		if !safePath(name) {
			return nil, errors.New("unsafe workspace path")
		}
		total += len(data)
		if total > MaxInputBytes {
			return nil, ErrOutputLimit
		}
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, name := range names {
		mode := int64(0600)
		uid := 10001
		if base {
			mode = 0444
			uid = 0
		}
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(files[name])), Uid: uid, Gid: uid, Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > maxArchive {
		return nil, ErrOutputLimit
	}
	return buf.Bytes(), nil
}

func unpack(data []byte) (map[string][]byte, error) {
	if len(data) > maxArchive {
		return nil, ErrOutputLimit
	}
	r := tar.NewReader(bytes.NewReader(data))
	files := map[string][]byte{}
	seen := map[string]bool{}
	total, nodes := int64(0), 0
	for {
		h, err := r.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		nodes++
		if nodes > maxFiles {
			return nil, ErrOutputLimit
		}
		name := strings.TrimPrefix(h.Name, "./")
		name = strings.TrimSuffix(name, "/")
		if (name == "." || name == "") && h.Typeflag == tar.TypeDir {
			continue
		}
		if !safePath(name) || seen[name] {
			return nil, errors.New("unsafe or duplicate candidate path")
		}
		seen[name] = true
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg, tar.TypeRegA:
			if h.Size < 0 || h.Size > maxArchive || total+h.Size > maxArchive {
				return nil, ErrOutputLimit
			}
			total += h.Size
			content, err := io.ReadAll(io.LimitReader(r, h.Size+1))
			if err != nil || int64(len(content)) != h.Size {
				return nil, errors.New("incomplete candidate archive")
			}
			files[name] = content
		default:
			return nil, errors.New("candidate links and special files are forbidden")
		}
	}
}
