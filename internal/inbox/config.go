package inbox

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// LoadSources reads trusted installation settings and separate private secrets.
func LoadSources(path string) ([]Source, error) {
	raw, err := privateFile(path, 64<<10)
	if err != nil {
		return nil, err
	}
	var config struct {
		Sources []struct {
			Source
			SecretFile string `json:"secret_file"`
		} `json:"sources"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&config) != nil || d.Decode(new(any)) != io.EOF || len(config.Sources) == 0 || len(config.Sources) > 64 {
		return nil, ErrPayload
	}
	result := make([]Source, 0, len(config.Sources))
	seen := map[string]bool{}
	for _, entry := range config.Sources {
		if entry.Source.Validate() != nil || seen[entry.ID] {
			return nil, ErrPayload
		}
		seen[entry.ID] = true
		secret, err := privateFile(entry.SecretFile, 4096)
		if err != nil {
			return nil, ErrPayload
		}
		secret = bytes.TrimSuffix(secret, []byte("\n"))
		if len(secret) < 32 {
			return nil, ErrPayload
		}
		entry.Source.Secret = secret
		result = append(result, entry.Source)
	}
	return result, nil
}

func privateFile(path string, max int64) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, ErrPayload
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrPayload
	}
	defer f.Close()
	info, err := f.Stat()
	link, linkErr := os.Lstat(path)
	if err != nil || linkErr != nil || !info.Mode().IsRegular() || link.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, ErrPayload
	}
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(raw)) > max {
		return nil, ErrPayload
	}
	return raw, nil
}
