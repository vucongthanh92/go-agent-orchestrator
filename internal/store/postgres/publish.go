package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"gorm.io/gorm"
)

type Publication struct {
	RunID        string
	Repository   string
	Branch       string
	BaseSHA      string
	CandidateSHA string
	CommitSHA    string
	PRURL        string
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// PublishFixture publishes verified built-in or live-generated synthetic fixtures. The durable
// operation and branch are bound to a run. Existing refs are never overwritten.
func (s Tasks) PublishFixture(ctx context.Context, runID, repository string, api github.API) (string, error) {
	if !repoPattern.MatchString(repository) || api == nil {
		return "", errors.New("invalid publisher configuration")
	}
	var prURL string
	err := s.DB.WithContext(ctx).Connection(func(db *gorm.DB) error {
		db = db.Session(&gorm.Session{NewDB: true})
		var locked bool
		if err := db.Raw("SELECT pg_try_advisory_lock(hashtextextended(?,0))", "publish/"+runID).Row().Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return errors.New("publication already in progress")
		}
		defer func() {
			unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			db.WithContext(unlockCtx).Exec("SELECT pg_advisory_unlock(hashtextextended(?,0))", "publish/"+runID)
		}()
		var run struct {
			ID           string
			State        string
			BaseSHA      string
			CandidateSHA string
			TestsDigest  string
			PlanDigest   string
			TargetBranch string
			CanonicalURL string
			Evidence     json.RawMessage
		}
		if err := db.Table("runs").Select("runs.id,runs.state,runs.base_sha,runs.candidate_sha,runs.tests_digest,runs.plan_digest,projects.target_branch,projects.canonical_url,run_verifications.evidence").
			Joins("JOIN projects ON projects.id=runs.project_id").
			Joins("JOIN run_verifications ON run_verifications.run_id=runs.id AND run_verifications.candidate_sha=runs.candidate_sha AND run_verifications.tests_digest=runs.tests_digest AND run_verifications.passed").
			Where("runs.id=? AND runs.state IN ('PUBLISHING','PR_CREATED') AND runs.cancel_requested_at IS NULL", runID).
			Where(`EXISTS(SELECT 1 FROM approvals a JOIN policy_versions p ON p.id=runs.policy_version_id
		        WHERE a.run_id=runs.id AND a.kind='publish' AND a.decision='approved'
		        AND a.base_sha=runs.base_sha AND a.candidate_sha=runs.candidate_sha
		        AND a.plan_digest=runs.plan_digest AND a.tests_digest=runs.tests_digest AND a.policy_digest=p.digest)`).
			Take(&run).Error; err != nil {
			return err
		}
		if run.CanonicalURL != "https://github.com/"+repository {
			return ErrForbidden
		}
		candidateFiles := workflow.FixtureCandidate()
		var draft *workflow.PublicationDraft
		branch := "issue/25/fixture-" + runID
		var saved struct{ Bundle []byte }
		liveErr := db.Table("live_workflows").Where("run_id=?", runID).Take(&saved).Error
		if liveErr == nil {
			var b, proof workflow.LiveBundle
			if json.Unmarshal(saved.Bundle, &b) != nil || json.Unmarshal(run.Evidence, &proof) != nil || liveDigest(b) != liveDigest(proof) || workflow.ValidateLiveBundle(b) != nil || b.CandidateDigest != run.CandidateSHA || b.TestsDigest != run.TestsDigest || b.PlanDigest != run.PlanDigest || !b.Verified || b.Review == nil || b.Review.Verdict != "approved" || len(b.Checks) < 2 || !b.Checks[0].Regression || !b.Checks[0].Stopped || !b.Checks[len(b.Checks)-1].Passed || !b.Checks[len(b.Checks)-1].Stopped {
				return errors.New("invalid live evidence")
			}
			for _, finding := range b.Review.Findings {
				if finding.Severity == "high" || finding.Severity == "critical" {
					return errors.New("blocking live finding")
				}
			}
			var err error
			candidateFiles, err = workflow.LiveCandidateFiles(b)
			if err != nil {
				return err
			}
			branch = "issue/31/fixture-" + runID
			draft = b.PublicationDraft
			if b.TaskPlan != nil {
				branch = "issue/41/fixture-" + runID
			}
		} else if errors.Is(liveErr, gorm.ErrRecordNotFound) {
			var report workflow.DemoReport
			_, expectedTests := workflow.FixtureContract()
			if json.Unmarshal(run.Evidence, &report) != nil || report.State != "READY_FOR_PR" || report.Candidate != run.CandidateSHA ||
				!report.Stopped || report.Review != "PASS" || report.Candidate != workflow.FixtureCandidateDigest() || report.Acceptance != expectedTests || run.TestsDigest != expectedTests {
				return errors.New("invalid fixture evidence")
			}
		} else {
			return liveErr
		}

		if err := db.Exec(`INSERT INTO publication_operations(run_id,repository,branch,base_sha,candidate_sha)
		    VALUES(?::text::uuid,?,?,?,?) ON CONFLICT(run_id) DO NOTHING`,
			runID, repository, branch, run.BaseSHA, run.CandidateSHA).Error; err != nil {
			return err
		}
		var operation Publication
		if err := db.Table("publication_operations").Where("run_id=?", runID).Take(&operation).Error; err != nil {
			return err
		}
		if operation.Repository != repository || operation.BaseSHA != run.BaseSHA || operation.CandidateSHA != run.CandidateSHA {
			return errors.New("publication operation changed")
		}
		if operation.PRURL != "" {
			var pr struct {
				Head   struct{ SHA string }
				Merged bool
				State  string
			}
			parts := strings.Split(strings.TrimRight(operation.PRURL, "/"), "/")
			number := parts[len(parts)-1]
			if number == "" || strings.Trim(number, "0123456789") != "" {
				return errors.New("invalid stored pull request URL")
			}
			if err := api.Call(ctx, "GET", "repos/"+repository+"/pulls/"+number, nil, &pr); err != nil {
				return err
			}
			next := ""
			reason := ""
			switch {
			case pr.Head.SHA != operation.CommitSHA:
				next = "NEEDS_HUMAN"
				reason = "PR_HEAD_CHANGED"
			case pr.Merged:
				next = "MERGED"
			case pr.State == "closed":
				next = "NEEDS_HUMAN"
				reason = "PR_CLOSED"
			}
			if next != "" {
				if err := db.Transaction(func(tx *gorm.DB) error {
					if next == "NEEDS_HUMAN" {
						if err := tx.Table("run_verifications").Where("run_id=?", runID).Update("passed", false).Error; err != nil {
							return err
						}
					}
					return tx.Exec(`WITH changed AS (
					    UPDATE runs SET state=?,stop_reason=NULLIF(?,''),state_version=state_version+1,updated_at=clock_timestamp()
					    WHERE id=?::text::uuid AND state IN ('PUBLISHING','PR_CREATED','HUMAN_REVIEW') RETURNING id,state_version)
					    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
					    SELECT gen_random_uuid(),id,'github','reconciliation','PR_RECONCILED',state_version FROM changed`, next, reason, runID).Error
				}); err != nil {
					return err
				}
				if next == "NEEDS_HUMAN" {
					return errors.New("pull request changed; human review required")
				}
			}
			prURL = operation.PRURL
			return nil
		}
		root := "repos/" + repository
		var base struct {
			SHA    string
			Commit struct{ Tree struct{ SHA string } }
		}
		if err := api.Call(ctx, "GET", root+"/commits/"+url.PathEscape(run.TargetBranch), nil, &base); err != nil {
			return err
		}
		if base.SHA != run.BaseSHA {
			return errors.New("target base advanced; renewed approval required")
		}
		if operation.CommitSHA == "" {
			var tree []map[string]string
			for path, content := range candidateFiles {
				tree = append(tree, map[string]string{"path": "testdata/published/" + runID + "/" + path, "mode": "100644", "type": "blob", "content": content})
			}
			var created struct{ SHA string }
			if err := api.Call(ctx, "POST", root+"/git/trees", map[string]any{"base_tree": base.Commit.Tree.SHA, "tree": tree}, &created); err != nil {
				return err
			}
			var commit struct{ SHA string }
			if err := api.Call(ctx, "POST", root+"/git/commits", map[string]any{"message": "Verified synthetic duplicate-credit fixture", "tree": created.SHA, "parents": []string{run.BaseSHA}}, &commit); err != nil {
				return err
			}
			if commit.SHA == "" {
				return errors.New("GitHub returned no commit")
			}
			if err := db.Table("publication_operations").Where("run_id=?", runID).Update("commit_sha", commit.SHA).Error; err != nil {
				return err
			}
			operation.CommitSHA = commit.SHA
		}
		var refs []struct {
			Ref    string
			Object struct{ SHA string }
		}
		if err := api.Call(ctx, "GET", root+"/git/matching-refs/heads/"+operation.Branch, nil, &refs); err != nil {
			return err
		}
		exists := false
		for _, ref := range refs {
			if ref.Ref == "refs/heads/"+operation.Branch {
				if ref.Object.SHA != operation.CommitSHA {
					return errors.New("publication branch changed")
				}
				exists = true
			}
		}
		if !exists {
			if err := api.Call(ctx, "POST", root+"/git/refs", map[string]string{"ref": "refs/heads/" + operation.Branch, "sha": operation.CommitSHA}, nil); err != nil {
				return err
			}
		}
		var prs []struct {
			HTMLURL string `json:"html_url"`
			Draft   bool
			Head    struct{ SHA string }
		}
		owner, _, _ := strings.Cut(repository, "/")
		endpoint := root + "/pulls?" + url.Values{"head": {owner + ":" + operation.Branch}, "base": {run.TargetBranch}, "state": {"all"}}.Encode()
		if err := api.Call(ctx, "GET", endpoint, nil, &prs); err != nil {
			return err
		}
		if len(prs) > 0 {
			if len(prs) != 1 || !prs[0].Draft || prs[0].Head.SHA != operation.CommitSHA {
				return errors.New("conflicting existing pull request")
			}
			prURL = prs[0].HTMLURL
		} else {
			var pr struct {
				HTMLURL string `json:"html_url"`
			}
			issue := 25
			if liveErr == nil {
				issue = 31
			}
			body := fmt.Sprintf("Synthetic fixture verified by independent Go checks.\n\nRun %s\nCandidate manifest %s\nAcceptance %s\n\nRefs #%d", runID, run.CandidateSHA, run.TestsDigest, issue)
			title := "Synthetic full-flow verification " + runID
			if draft != nil {
				title = draft.Title
				body = draft.Body + "\n\n" + body
			}
			if err := api.Call(ctx, "POST", root+"/pulls", map[string]any{"title": title, "body": body, "head": operation.Branch, "base": run.TargetBranch, "draft": true}, &pr); err != nil {
				return err
			}
			prURL = pr.HTMLURL
		}
		if prURL == "" {
			return errors.New("GitHub returned no pull request URL")
		}
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Table("publication_operations").Where("run_id=?", runID).Update("pr_url", prURL).Error; err != nil {
				return err
			}
			return tx.Exec(`WITH changed AS (
			    UPDATE runs SET state='PR_CREATED',state_version=state_version+1,updated_at=clock_timestamp()
			    WHERE id=?::text::uuid AND state='PUBLISHING' RETURNING id,state_version)
			    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
			    SELECT gen_random_uuid(),id,'publisher','fixture','PR_CREATED',state_version FROM changed`, runID).Error
		})
	})
	return prURL, err
}
