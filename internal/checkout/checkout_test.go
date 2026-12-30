package checkout

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

type fakeStore struct {
	sources []Source // one per call; the last repeats
	err     error
	calls   int
}

func (f *fakeStore) CheckoutSource(context.Context, string, string) (Source, error) {
	f.calls++
	if f.calls > len(f.sources) {
		return f.sources[len(f.sources)-1], f.err
	}
	return f.sources[f.calls-1], nil
}

func (f *fakeStore) Credential(_ context.Context, user string) (string, error) {
	if user != "owner" {
		return "", errors.New("signed out")
	}
	return "synthetic-token", nil
}

type publicReader struct{ request *Request }

func (p publicReader) Checkout(_ context.Context, token string, request Request) (Workspace, error) {
	*p.request = request
	return Workspace{Digest: "public:" + token}, nil
}

type appReader struct{ request *Request }

func (a appReader) Checkout(_ context.Context, installation int64, request Request) (Workspace, error) {
	*a.request = request
	return Workspace{Digest: fmt.Sprint("app:", installation)}, nil
}

func TestServiceChoosesAccessAndRechecks(t *testing.T) {
	source := Source{UserID: "owner", RepositoryID: 701, Branch: "main", BaseSHA: "sha", PolicyDigest: "one", MaxFiles: 5000, MaxBytes: 16 << 20}
	change := func(edit func(*Source)) Source {
		changed := source
		edit(&changed)
		return changed
	}
	private := change(func(s *Source) { s.ReadInstallationID, s.MaxFiles, s.MaxBytes = 91, 7, 1<<20 })
	lost := errors.New("access lost")
	for _, tc := range []struct {
		name   string
		store  *fakeStore
		noApp  bool
		digest string
		files  int
		bytes  int64
		want   error
	}{
		{"public, sandbox bound", &fakeStore{sources: []Source{source}}, false, "public:synthetic-token", sandbox.MaxEntries, sandbox.MaxInputBytes, nil},
		{"private, owner limit", &fakeStore{sources: []Source{private}}, false, "app:91", 7, 1 << 20, nil},
		{"no read App", &fakeStore{sources: []Source{private}}, true, "", 0, 0, ErrAccess},
		{"signed out", &fakeStore{sources: []Source{change(func(s *Source) { s.UserID = "other" })}}, false, "", 0, 0, ErrAccess},
		{"policy changed", &fakeStore{sources: []Source{source, change(func(s *Source) { s.PolicyDigest = "two" })}}, false, "", sandbox.MaxEntries, sandbox.MaxInputBytes, ErrNotReady},
		{"access lost", &fakeStore{sources: []Source{source}, err: lost}, false, "", sandbox.MaxEntries, sandbox.MaxInputBytes, lost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got Request
			service := Service{Store: tc.store, GitHub: publicReader{&got}, ReadApp: appReader{&got}}
			if tc.noApp {
				service.ReadApp = nil
			}
			workspace, err := service.Run(t.Context(), "project", "run")
			if !errors.Is(err, tc.want) || workspace.Digest != tc.digest || got.MaxFiles != tc.files || got.MaxBytes != tc.bytes {
				t.Fatalf("workspace %q request %+v error %v", workspace.Digest, got, err)
			}
		})
	}
}

func TestCheckTreeCountsDirectories(t *testing.T) {
	request := Request{MaxFiles: 1, MaxBytes: 1}
	listing := []Entry{{Path: "a", Mode: "100644"}}
	for i := 1; i < sandbox.MaxEntries; i++ {
		listing = append(listing, Entry{Path: fmt.Sprint("d", i), Mode: "040000"})
	}
	if _, err := CheckTree(request, "tree", listing); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckTree(request, "tree", append(listing, Entry{Path: "one-more", Mode: "040000"})); !errors.Is(err, ErrRejected) {
		t.Fatal("directories are not counted", err)
	}
	if _, err := CheckTree(request, "tree", nil); !errors.Is(err, ErrRejected) {
		t.Fatal("empty tree accepted", err)
	}
}
