//go:build darwin || linux

// Package draftpublish reconciles a verified real candidate with one GitHub draft.
package draftpublish

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/acceptance"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
)

var ErrConflict = errors.New("draft publication state changed; owner review required")
var ErrUnconfirmed = errors.New("draft creation unconfirmed; reconcile before any further write")

var commitID = regexp.MustCompile(`^[a-f0-9]{40}$`)
var runID = regexp.MustCompile(`^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

type Target struct {
	ProjectID, RunID, Repository, Branch, BaseSHA, CandidateDigest, ManifestDigest string
	RepositoryID, InstallationID                                                   int64
}

type Operation struct {
	CommitSHA, PRURL string
	DraftRequested   bool
}

type Journal interface {
	Approved(ctx context.Context, project, run string) (Target, acceptance.DraftManifest, error)
	Reserve(ctx context.Context, target Target, branch string) (Operation, error)
	SaveCommit(ctx context.Context, run, sha string) error
	MarkDraftRequested(ctx context.Context, run string) error
	Complete(ctx context.Context, run, url string) error
}

type Store interface {
	WithDraftLock(ctx context.Context, run string, work func(Journal) error) error
}

type RepositoryGrant interface {
	OpenDraftRepository(ctx context.Context, installationID, repositoryID int64, repository string) (github.API, error)
}

type Service struct {
	Store Store
	Grant RepositoryGrant
}

type pull struct {
	Number     int64
	HTMLURL    string `json:"html_url"`
	Draft      bool
	State      string
	Head, Base struct {
		Ref, SHA string
		Repo     struct{ ID int64 }
	}
}

func (s Service) Publish(ctx context.Context, project, run string) (string, error) {
	if s.Store == nil || s.Grant == nil || !runID.MatchString(run) || !runID.MatchString(project) {
		return "", ErrConflict
	}
	var result string
	err := s.Store.WithDraftLock(ctx, run, func(j Journal) error {
		target, manifest, err := j.Approved(ctx, project, run)
		if err != nil {
			return err
		}
		if target.ProjectID != project || target.RunID != run || target.ManifestDigest != manifest.Digest() ||
			target.RepositoryID != manifest.RepositoryID || target.BaseSHA != manifest.Binding.BaseSHA || target.CandidateDigest != manifest.CandidateDigest ||
			manifest.Binding.ProjectID != project || manifest.Binding.RunID != run || !commitID.MatchString(target.BaseSHA) || len(manifest.Edits) == 0 {
			return ErrConflict
		}
		branch := "gao/run-" + run
		op, err := j.Reserve(ctx, target, branch)
		if err != nil {
			return err
		}
		api, err := s.Grant.OpenDraftRepository(ctx, target.InstallationID, target.RepositoryID, target.Repository)
		if err != nil {
			return err
		}
		root := "repos/" + target.Repository
		checkTarget := func() error {
			current, _, err := j.Approved(ctx, project, run)
			if err != nil {
				return err
			}
			if current != target {
				return ErrConflict
			}
			return nil
		}
		checkBase := func() (string, error) {
			var base struct {
				SHA    string
				Commit struct{ Tree struct{ SHA string } }
			}
			if err := api.Call(ctx, "GET", root+"/commits/"+url.PathEscape(target.Branch), nil, &base); err != nil {
				return "", err
			}
			if base.SHA != target.BaseSHA || !commitID.MatchString(base.Commit.Tree.SHA) {
				return "", ErrConflict
			}
			return base.Commit.Tree.SHA, nil
		}
		tree, err := checkBase()
		if err != nil {
			return err
		}
		if op.CommitSHA == "" {
			if err := checkTarget(); err != nil {
				return err
			}
			sha, err := createCommit(ctx, api, root, tree, target, manifest, checkTarget)
			if err != nil {
				return err
			}
			if err := j.SaveCommit(ctx, run, sha); err != nil {
				return err
			}
			op.CommitSHA = sha
		}
		if !commitID.MatchString(op.CommitSHA) {
			return ErrConflict
		}
		var refs []struct {
			Ref    string
			Object struct{ SHA string }
		}
		if err := api.Call(ctx, "GET", root+"/git/matching-refs/heads/"+branch, nil, &refs); err != nil {
			return err
		}
		if refs == nil {
			return ErrConflict
		}
		found := false
		for _, ref := range refs {
			if ref.Ref != "refs/heads/"+branch {
				continue
			}
			if ref.Object.SHA != op.CommitSHA || found {
				return ErrConflict
			}
			found = true
		}
		if !found {
			if op.DraftRequested || op.PRURL != "" {
				return ErrConflict
			}
			if err := checkTarget(); err != nil {
				return err
			}
			if _, err := checkBase(); err != nil {
				return err
			}
			var created struct {
				Ref    string
				Object struct{ SHA string }
			}
			if err := api.Call(ctx, "POST", root+"/git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": op.CommitSHA}, &created); err != nil {
				return err
			}
			if created.Ref != "refs/heads/"+branch || created.Object.SHA != op.CommitSHA {
				return ErrConflict
			}
		}
		owner, _, _ := strings.Cut(target.Repository, "/")
		query := url.Values{"head": {owner + ":" + branch}, "base": {target.Branch}, "state": {"all"}, "per_page": {"2"}}
		var pulls []pull
		if err := api.Call(ctx, "GET", root+"/pulls?"+query.Encode(), nil, &pulls); err != nil {
			return err
		}
		if pulls == nil {
			return ErrConflict
		}
		var draft pull
		switch len(pulls) {
		case 0:
			if op.DraftRequested || op.PRURL != "" {
				return ErrUnconfirmed
			}
			if err := checkTarget(); err != nil {
				return err
			}
			if _, err := checkBase(); err != nil {
				return err
			}
			if err := j.MarkDraftRequested(ctx, run); err != nil {
				return err
			}
			body := fmt.Sprintf("Verified candidate %s\n\nAcceptance bundle %s\n\nRun %s", target.CandidateDigest, manifest.BundleDigest, run)
			if err := api.Call(ctx, "POST", root+"/pulls", map[string]any{"title": "Verified candidate " + run, "body": body, "head": branch, "base": target.Branch, "draft": true}, &draft); err != nil {
				return errors.Join(ErrUnconfirmed, err)
			}
		case 1:
			if !op.DraftRequested && op.PRURL == "" {
				return ErrConflict
			}
			draft = pulls[0]
		default:
			return ErrConflict
		}
		if !validDraft(draft, target, branch, op) {
			return ErrConflict
		}
		if err := checkTarget(); err != nil {
			return err
		}
		if err := j.Complete(ctx, run, draft.HTMLURL); err != nil {
			return err
		}
		result = draft.HTMLURL
		return nil
	})
	return result, err
}

func validDraft(pr pull, t Target, branch string, op Operation) bool {
	return pr.Number > 0 && pr.HTMLURL == "https://github.com/"+t.Repository+"/pull/"+strconv.FormatInt(pr.Number, 10) &&
		pr.Draft && pr.State == "open" && pr.Head.Repo.ID == t.RepositoryID && pr.Base.Repo.ID == t.RepositoryID &&
		pr.Head.Ref == branch && pr.Head.SHA == op.CommitSHA && pr.Base.Ref == t.Branch && pr.Base.SHA == t.BaseSHA &&
		(op.PRURL == "" || op.PRURL == pr.HTMLURL)
}

func createCommit(ctx context.Context, api github.API, root, tree string, t Target, m acceptance.DraftManifest, authorize func() error) (string, error) {
	entries := make([]map[string]any, 0, len(m.Edits))
	for _, edit := range m.Edits {
		entry := map[string]any{"path": edit.Path, "mode": "100644", "type": "blob"}
		if edit.Delete {
			entry["sha"] = nil
		} else {
			// GitHub's inline tree content is text. Upload blobs to preserve binary bytes.
			if err := authorize(); err != nil {
				return "", err
			}
			var blob struct{ SHA string }
			if err := api.Call(ctx, "POST", root+"/git/blobs", blobInput(edit.Contents), &blob); err != nil {
				return "", err
			}
			hash := sha1.New()
			fmt.Fprintf(hash, "blob %d\x00", len(edit.Contents))
			hash.Write(edit.Contents)
			if blob.SHA != fmt.Sprintf("%x", hash.Sum(nil)) {
				return "", ErrConflict
			}
			entry["sha"] = blob.SHA
		}
		entries = append(entries, entry)
	}
	if err := authorize(); err != nil {
		return "", err
	}
	var created struct{ SHA string }
	if err := api.Call(ctx, "POST", root+"/git/trees", map[string]any{"base_tree": tree, "tree": entries}, &created); err != nil {
		return "", err
	}
	if !commitID.MatchString(created.SHA) || created.SHA == tree {
		return "", ErrConflict
	}
	if err := authorize(); err != nil {
		return "", err
	}
	var commit struct{ SHA string }
	if err := api.Call(ctx, "POST", root+"/git/commits", map[string]any{"message": "Verified candidate " + t.CandidateDigest, "tree": created.SHA, "parents": []string{t.BaseSHA}}, &commit); err != nil {
		return "", err
	}
	if !commitID.MatchString(commit.SHA) {
		return "", ErrConflict
	}
	return commit.SHA, nil
}

func blobInput(data []byte) map[string]string {
	return map[string]string{"content": base64.StdEncoding.EncodeToString(data), "encoding": "base64"}
}
