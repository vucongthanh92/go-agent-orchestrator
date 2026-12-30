package execution

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestProfileRules(t *testing.T) {
	check := func(argv ...string) func(*Settings) {
		return func(s *Settings) { s.Checks = [][]string{{"go", "test", "./..."}, argv} }
	}
	for name, tc := range map[string]struct {
		change func(*Settings)
		valid  bool
	}{
		"default":               {func(*Settings) {}, true},
		"nested module":         {func(s *Settings) { s.ModuleDir, s.AllowedPaths = "services/pay", []string{"services/pay/internal"} }, true},
		"tagged check":          {check("go", "test", "-count=1", "-tags=unit,fast", "-run=^TestCredit$", "./internal/..."), true},
		"no repairs":            {func(s *Settings) { s.Limits.MaxRepairs = 0 }, true},
		"partial Go version":    {func(s *Settings) { s.GoVersion = "1.27" }, false},
		"module escape":         {func(s *Settings) { s.ModuleDir = "../other" }, false},
		"absolute module":       {func(s *Settings) { s.ModuleDir = "/etc" }, false},
		"no checks":             {func(s *Settings) { s.Checks = nil }, false},
		"no test check":         {func(s *Settings) { s.Checks = [][]string{{"go", "vet", "./..."}} }, false},
		"duplicate check":       {check("go", "test", "./..."), false},
		"shell program":         {check("sh", "-c", "go test ./..."), false},
		"shell text":            {check("go", "test", "./...;id"), false},
		"go run":                {check("go", "run", "./cmd/tool"), false},
		"go generate":           {check("go", "generate", "./..."), false},
		"exec flag":             {check("go", "test", "-exec=/bin/sh", "./..."), false},
		"toolexec flag":         {check("go", "build", "-toolexec=/bin/sh", "./..."), false},
		"vettool flag":          {check("go", "vet", "-vettool=/bin/sh", "./..."), false},
		"output flag":           {check("go", "build", "-o=/tmp/x", "./..."), false},
		"module flag":           {check("go", "test", "-mod=mod", "./..."), false},
		"separate flag value":   {check("go", "test", "-count", "1", "./..."), false},
		"flag after package":    {check("go", "test", "./...", "-race"), false},
		"package escape":        {check("go", "test", "./../other"), false},
		"remote package":        {check("go", "test", "example.com/x"), false},
		"missing package":       {check("go", "test", "-race"), false},
		"no allowed path":       {func(s *Settings) { s.AllowedPaths = nil }, false},
		"path escape":           {func(s *Settings) { s.AllowedPaths = []string{"internal/../../x"} }, false},
		"unclean path":          {func(s *Settings) { s.AllowedPaths = []string{"internal/"} }, false},
		"glob path":             {func(s *Settings) { s.AllowedPaths = []string{"internal/*"} }, false},
		"CI path":               {func(s *Settings) { s.AllowedPaths = []string{".github/workflows"} }, false},
		"Git metadata any case": {func(s *Settings) { s.AllowedPaths = []string{"vendor/.GIT/config"} }, false},
		"credential file":       {func(s *Settings) { s.AllowedPaths = []string{"config/.env.local"} }, false},
		"outside module":        {func(s *Settings) { s.ModuleDir, s.AllowedPaths = "services/pay", []string{"services/payroll"} }, false},
		"allowed and denied":    {func(s *Settings) { s.AllowedPaths, s.DeniedPaths = []string{"internal/a"}, []string{"internal"} }, false},
		"too much memory":       {func(s *Settings) { s.Limits.MemoryMB = 4096 }, false},
		"zero timeout":          {func(s *Settings) { s.Limits.CheckTimeoutSeconds = 0 }, false},
		"too many repairs":      {func(s *Settings) { s.Limits.MaxRepairs = 3 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			settings := Default()
			tc.change(&settings)
			profile, err := New(701, "main", settings)
			if (err == nil) != tc.valid || (err != nil && !errors.Is(err, ErrInvalidProfile)) {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if !tc.valid {
				return
			}
			raw, err := json.Marshal(profile)
			if err != nil {
				t.Fatal(err)
			}
			if saved, err := Parse(raw); err != nil || !reflect.DeepEqual(saved, profile) {
				t.Fatal("stored profile changed", saved, err)
			}
		})
	}
}

func TestProfileRequiresTrustedBinding(t *testing.T) {
	if _, err := New(0, "main", Default()); !errors.Is(err, ErrInvalidProfile) {
		t.Fatal("missing repository accepted", err)
	}
	if _, err := New(701, " ", Default()); !errors.Is(err, ErrInvalidProfile) {
		t.Fatal("missing branch accepted", err)
	}
	for _, raw := range []string{``, `null`, `{}`, `{"schema_version":1,"shell":"sh"}`} {
		if _, err := Parse([]byte(raw)); !errors.Is(err, ErrInvalidProfile) {
			t.Fatalf("accepted %q", raw)
		}
	}
}
