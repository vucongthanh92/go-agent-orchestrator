package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// FixtureContract identifies the immutable synthetic acceptance bundle.
func FixtureContract() (string, string) {
	return digest(fixturePlan), acceptanceDigest()
}

// FixtureCandidate returns the existing deterministic fixture used by the demo.
func FixtureCandidate() map[string]string { return fixtureFiles(candidate) }

// FixtureBaseSource supplies only the compiled-in synthetic baseline.
func FixtureBaseSource() string { return base }

func FixtureCandidateDigest() string { return manifest(FixtureCandidate()) }

// ProveFixtureBase runs only the frozen base acceptance before test approval.
func ProveFixtureBase(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "approved-base-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for path, content := range fixtureFiles(base) {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0600); err != nil {
			return err
		}
	}
	proof := check(ctx, dir, "base")
	after, err := inspect(dir)
	if err != nil {
		return err
	}
	if after != manifest(fixtureFiles(base)) || proof.Outcome != "EXPECTED_REGRESSION" {
		return errors.New("frozen acceptance did not prove the base regression")
	}
	return nil
}
