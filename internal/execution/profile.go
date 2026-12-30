// Package execution defines the owner-approved boundary for work on a real
// repository. It validates configuration only and never runs a command.
package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
)

// ErrInvalidProfile wraps every validation message that is safe to show the owner.
var ErrInvalidProfile = errors.New("invalid execution profile")

const schemaVersion = 1

var (
	imageDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	goVersion   = regexp.MustCompile(`^1\.[0-9]{2}\.[0-9]{1,2}$`)
	goPackage   = regexp.MustCompile(`^\.(/[A-Za-z0-9_.-]+)*$`)
	countFlag   = regexp.MustCompile(`^-count=[1-9][0-9]?$`)
	tagsFlag    = regexp.MustCompile(`^-tags=[A-Za-z0-9_.]+(,[A-Za-z0-9_.]+)*$`)
	runFlag     = regexp.MustCompile(`^-run=[A-Za-z0-9_^$|()/.*+-]{1,128}$`)
	cleanPath   = regexp.MustCompile(`^[A-Za-z0-9_@+. /-]{1,200}$`)
	secretFile  = regexp.MustCompile(`(?i)^(\.env(\..*)?|\.netrc|\.npmrc|id_[a-z0-9]+|.*\.(pem|key|p12|pfx))$`)
)

// Settings are chosen by the owner.
type Settings struct {
	VerifierImage string     `json:"verifier_image,omitempty"`
	GoVersion     string     `json:"go_version"`
	ModuleDir     string     `json:"module_dir"`
	Checks        [][]string `json:"checks"`
	AllowedPaths  []string   `json:"allowed_paths"`
	DeniedPaths   []string   `json:"denied_paths"`
	Limits        Limits     `json:"limits"`
}

// Limits are owner maximums. Checkout also applies the current sandbox bounds,
// which can be lower for files and bytes.
type Limits struct {
	MaxFiles            int   `json:"max_files"`
	MaxBytes            int64 `json:"max_bytes"`
	CheckTimeoutSeconds int   `json:"check_timeout_seconds"`
	MemoryMB            int   `json:"memory_mb"`
	Processes           int   `json:"processes"`
	MaxRepairs          int   `json:"max_repairs"`
}

// Profile adds the repository binding, which only trusted code supplies.
type Profile struct {
	SchemaVersion int    `json:"schema_version"`
	RepositoryID  int64  `json:"repository_id"`
	TargetBranch  string `json:"target_branch"`
	Settings
}

// Default is a starting point for the owner. It is not active until saved.
func Default() Settings {
	return Settings{
		GoVersion:    "1.27.5",
		ModuleDir:    ".",
		Checks:       [][]string{{"go", "test", "./..."}, {"go", "test", "-race", "./..."}, {"go", "vet", "./..."}},
		AllowedPaths: []string{"."},
		DeniedPaths:  []string{},
		Limits:       Limits{MaxFiles: 2000, MaxBytes: 8 << 20, CheckTimeoutSeconds: 300, MemoryMB: 1024, Processes: 128, MaxRepairs: 1},
	}
}

func New(repositoryID int64, targetBranch string, settings Settings) (Profile, error) {
	if settings.DeniedPaths == nil {
		settings.DeniedPaths = []string{}
	}
	profile := Profile{SchemaVersion: schemaVersion, RepositoryID: repositoryID, TargetBranch: targetBranch, Settings: settings}
	return profile, profile.validate()
}

// Parse reads a stored profile and applies the current rules again.
func Parse(raw []byte) (Profile, error) {
	var profile Profile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&profile) != nil || decoder.Decode(new(any)) != io.EOF {
		return Profile{}, invalid("stored profile is not readable")
	}
	if err := profile.validate(); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

// Protected reports paths that no profile may open for changes.
func Protected(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	for _, part := range parts {
		if part == ".git" || part == ".gitmodules" {
			return true
		}
	}
	switch parts[0] {
	case ".github", ".gitlab", ".circleci", ".buildkite", ".gitlab-ci.yml", ".travis.yml", "azure-pipelines.yml", "jenkinsfile":
		return true
	}
	return secretFile.MatchString(parts[len(parts)-1])
}

func (p Profile) validate() error {
	if p.SchemaVersion != schemaVersion || p.RepositoryID <= 0 || strings.TrimSpace(p.TargetBranch) == "" {
		return invalid("linked repository and target branch required")
	}
	if p.VerifierImage != "" && !imageDigest.MatchString(p.VerifierImage) {
		return invalid("verifier image must be a local SHA-256 image ID")
	}
	if !goVersion.MatchString(p.GoVersion) {
		return invalid("use a full Go version such as 1.27.5")
	}
	if !validPath(p.ModuleDir) || Protected(p.ModuleDir) {
		return invalid("module directory must be a path inside the repository")
	}
	if err := validateChecks(p.Checks); err != nil {
		return err
	}
	if len(p.AllowedPaths) == 0 {
		return invalid("allow at least one path")
	}
	for _, list := range [][]string{p.AllowedPaths, p.DeniedPaths} {
		if len(list) > 50 {
			return invalid("use at most 50 paths in each list")
		}
		seen := map[string]bool{}
		for _, name := range list {
			if !validPath(name) || seen[name] {
				return invalid("path %q must be unique, relative and normalized", name)
			}
			seen[name] = true
		}
	}
	for _, name := range p.AllowedPaths {
		if Protected(name) {
			return invalid("path %q is always protected", name)
		}
		if !within(p.ModuleDir, name) {
			return invalid("path %q is outside the module directory", name)
		}
		for _, denied := range p.DeniedPaths {
			if within(denied, name) {
				return invalid("path %q is both allowed and denied", name)
			}
		}
	}
	return p.Limits.validate()
}

func (l Limits) validate() error {
	for _, limit := range []struct {
		name            string
		value, min, max int64
	}{
		{"max_files", int64(l.MaxFiles), 1, 5000},
		{"max_bytes", l.MaxBytes, 1 << 20, 16 << 20},
		{"check_timeout_seconds", int64(l.CheckTimeoutSeconds), 10, 600},
		{"memory_mb", int64(l.MemoryMB), 256, 2048},
		{"processes", int64(l.Processes), 16, 128},
		{"max_repairs", int64(l.MaxRepairs), 0, 2},
	} {
		if limit.value < limit.min || limit.value > limit.max {
			return invalid("%s must be between %d and %d", limit.name, limit.min, limit.max)
		}
	}
	return nil
}

// Checks are argument lists, never shell text. Flags that can start another
// program, write files or change the module are not on the list.
func validateChecks(checks [][]string) error {
	if len(checks) == 0 || len(checks) > 8 {
		return invalid("use between 1 and 8 checks")
	}
	seen, tests := map[string]bool{}, 0
	for _, argv := range checks {
		command := strings.Join(argv, " ")
		if len(argv) < 3 || len(argv) > 12 || argv[0] != "go" || seen[command] {
			return invalid("check %q must be a unique go command with a package", command)
		}
		seen[command] = true
		flags := map[string]bool{}
		packages := 0
		for _, arg := range argv[2:] {
			if goPackage.MatchString(arg) && !strings.Contains(arg+"/", "/../") {
				packages++
				continue
			}
			name, _, _ := strings.Cut(arg, "=")
			if packages != 0 || flags[name] || !allowedFlag(argv[1], arg) {
				return invalid("check %q uses unsupported argument %q", command, arg)
			}
			flags[name] = true
		}
		if packages == 0 {
			return invalid("check %q needs a package such as ./...", command)
		}
		switch argv[1] {
		case "test":
			tests++
		case "vet", "build":
		default:
			return invalid("check %q must use go test, go vet or go build", command)
		}
	}
	if tests == 0 {
		return invalid("include at least one go test check")
	}
	return nil
}

func allowedFlag(command, arg string) bool {
	if tagsFlag.MatchString(arg) {
		return true
	}
	switch command {
	case "build":
		return arg == "-race"
	case "test":
		return arg == "-race" || arg == "-short" || arg == "-v" || countFlag.MatchString(arg) || runFlag.MatchString(arg)
	}
	return false
}

func validPath(name string) bool {
	return cleanPath.MatchString(name) && strings.TrimSpace(name) == name && path.Clean(name) == name &&
		!path.IsAbs(name) && name != ".." && !strings.HasPrefix(name, "../") && !strings.HasPrefix(name, "-")
}

func within(root, name string) bool {
	return root == "." || name == root || strings.HasPrefix(name, root+"/")
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidProfile, fmt.Sprintf(format, args...))
}
