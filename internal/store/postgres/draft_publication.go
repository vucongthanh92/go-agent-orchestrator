//go:build darwin || linux

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/acceptance"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/draftpublish"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type draftRecord struct {
	Kind     string                   `json:"kind"`
	Digest   string                   `json:"publication_digest"`
	Manifest acceptance.DraftManifest `json:"manifest"`
}

// StageDraftCandidate records a sealed result from the offline verifier so the
// existing owner approval API can approve its exact candidate digest.
func (s GitHubOwner) StageDraftCandidate(ctx context.Context, candidate acceptance.DraftCandidate) error {
	manifest, err := candidate.Manifest()
	if err != nil {
		return err
	}
	b := manifest.Binding
	data, err := json.Marshal(draftRecord{Kind: "repository_draft", Digest: manifest.Digest(), Manifest: manifest})
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var project struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("id=?", b.ProjectID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&project).Error; err != nil {
			return err
		}
		var run struct {
			ID         string
			FenceToken int64
			State      string
		}
		if err := tx.Table("runs").Select("id,fence_token,state").Where("id=? AND project_id=? AND cancel_requested_at IS NULL AND worker_id IS NULL AND lease_until IS NULL", b.RunID, b.ProjectID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run).Error; err != nil {
			return err
		}
		if run.State == "READY_FOR_PR" {
			var count int64
			err := tx.Table("run_verifications").Where("run_id=? AND candidate_sha=? AND passed AND evidence->>'publication_digest'=?", b.RunID, manifest.CandidateDigest, manifest.Digest()).Count(&count).Error
			if err != nil {
				return err
			}
			if count != 1 {
				return draftpublish.ErrConflict
			}
			return nil
		}
		scoped := GitHubOwner{DB: tx}
		if err := scoped.CheckBaseApprovals(ctx, b.ProjectID, b.RunID, b.BaseSHA, b.PolicyDigest, manifest.ProfileDigest, manifest.PlanDigest, manifest.BundleDigest); err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO run_verifications(run_id,fence_token,candidate_sha,tests_digest,passed,evidence)
			VALUES(?,?,?,?,true,?::jsonb)`, b.RunID, run.FenceToken, manifest.CandidateDigest, manifest.BundleDigest, string(data)).Error; err != nil {
			return err
		}
		return tx.Exec(`WITH changed AS (
			UPDATE runs SET state='READY_FOR_PR',candidate_sha=?,state_version=state_version+1,updated_at=clock_timestamp()
			WHERE id=? RETURNING id,state_version)
			INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
			SELECT gen_random_uuid(),id,'verifier','repository','CANDIDATE_VERIFIED',state_version FROM changed`, manifest.CandidateDigest, b.RunID).Error
	})
}

func (s GitHubOwner) WithDraftLock(ctx context.Context, run string, work func(draftpublish.Journal) error) error {
	return s.DB.WithContext(ctx).Connection(func(db *gorm.DB) error {
		db = db.Session(&gorm.Session{NewDB: true})
		var locked bool
		if err := db.Raw("SELECT pg_try_advisory_lock(hashtextextended(?,0))", "publish/"+run).Row().Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return errors.New("publication already in progress")
		}
		defer func() {
			unlock, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			db.WithContext(unlock).Exec("SELECT pg_advisory_unlock(hashtextextended(?,0))", "publish/"+run)
		}()
		return work(draftJournal{db: db})
	})
}

type draftJournal struct{ db *gorm.DB }

func (j draftJournal) Approved(ctx context.Context, project, run string) (draftpublish.Target, acceptance.DraftManifest, error) {
	var target draftpublish.Target
	var row struct {
		OwnerID, CanonicalURL, PolicyDigest, PlanDigest, TestsDigest string
		Evidence                                                     []byte
		draftpublish.Target                                          `gorm:"embedded"`
	}
	err := scopedRuns(j.db.WithContext(ctx), project, "").
		Select(`tasks.owner_id,projects.canonical_url,policy_versions.digest AS policy_digest,runs.plan_digest,runs.tests_digest,
			runs.project_id,runs.id AS run_id,projects.target_branch AS branch,runs.base_sha,runs.candidate_sha AS candidate_digest,
			b.repository_id,g.installation_id,v.evidence`).
		Joins("JOIN projects ON projects.id=runs.project_id").
		Joins("JOIN github_project_bindings b ON b.project_id=projects.id AND b.org_id=projects.org_id").
		Joins("JOIN github_publish_grants g ON g.project_id=projects.id AND g.installation_id<>b.read_installation_id").
		Joins("JOIN run_verifications v ON v.run_id=runs.id AND v.candidate_sha=runs.candidate_sha AND v.tests_digest=runs.tests_digest AND v.passed").
		Where("runs.id=? AND runs.state IN ('PUBLISHING','PR_CREATED') AND runs.cancel_requested_at IS NULL", run).
		Where("NOT EXISTS (SELECT 1 FROM policy_versions newer WHERE newer.project_id=runs.project_id AND newer.revision>policy_versions.revision)").
		Where(`EXISTS (SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=tasks.owner_id AND a.kind='publish' AND a.decision='approved'
			AND a.base_sha=runs.base_sha AND a.plan_digest=runs.plan_digest AND a.tests_digest=runs.tests_digest
			AND a.candidate_sha=runs.candidate_sha AND a.policy_digest=policy_versions.digest)`).
		Take(&row).Error
	if err != nil {
		return target, acceptance.DraftManifest{}, err
	}
	if _, err := (GitHubOwner{DB: j.db}).ManualTaskRepository(ctx, project, row.OwnerID); err != nil {
		return target, acceptance.DraftManifest{}, err
	}
	var saved draftRecord
	if json.Unmarshal(row.Evidence, &saved) != nil || saved.Kind != "repository_draft" || saved.Manifest.Digest() != saved.Digest ||
		saved.Manifest.Binding.PolicyDigest != row.PolicyDigest || saved.Manifest.PlanDigest != row.PlanDigest || saved.Manifest.BundleDigest != row.TestsDigest {
		return target, acceptance.DraftManifest{}, draftpublish.ErrConflict
	}
	target = row.Target
	target.Repository = strings.TrimPrefix(row.CanonicalURL, "https://github.com/")
	if row.CanonicalURL != "https://github.com/"+target.Repository || !repoPattern.MatchString(target.Repository) {
		return target, acceptance.DraftManifest{}, draftpublish.ErrConflict
	}
	target.ManifestDigest = saved.Digest
	return target, saved.Manifest, nil
}

func (j draftJournal) Reserve(ctx context.Context, t draftpublish.Target, branch string) (draftpublish.Operation, error) {
	db := j.db.WithContext(ctx)
	var row struct {
		Repository, Branch, BaseSHA, CandidateSHA string
		draftpublish.Operation                    `gorm:"embedded"`
	}
	err := db.Exec(`INSERT INTO publication_operations(run_id,repository,branch,base_sha,candidate_sha)
		VALUES (?,?,?,?,?) ON CONFLICT(run_id) DO NOTHING`, t.RunID, t.Repository, branch, t.BaseSHA, t.CandidateDigest).Error
	if err != nil {
		return row.Operation, err
	}
	err = db.Table("publication_operations").Select("repository,branch,base_sha,candidate_sha,COALESCE(commit_sha,'') AS commit_sha,COALESCE(pr_url,'') AS pr_url,draft_requested").Where("run_id=?", t.RunID).Take(&row).Error
	if err == nil && (row.Repository != t.Repository || row.Branch != branch || row.BaseSHA != t.BaseSHA || row.CandidateSHA != t.CandidateDigest) {
		err = draftpublish.ErrConflict
	}
	return row.Operation, err
}

func (j draftJournal) SaveCommit(ctx context.Context, run, sha string) error {
	return requireDraftUpdate(j.db.WithContext(ctx).Table("publication_operations").Where("run_id=? AND commit_sha IS NULL AND NOT draft_requested", run).Update("commit_sha", sha))
}

func (j draftJournal) MarkDraftRequested(ctx context.Context, run string) error {
	return requireDraftUpdate(j.db.WithContext(ctx).Table("publication_operations").Where("run_id=? AND commit_sha IS NOT NULL AND NOT draft_requested", run).Update("draft_requested", true))
}

func (j draftJournal) Complete(ctx context.Context, run, url string) error {
	return j.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current struct{ ID string }
		if err := tx.Table("runs").Select("id").Where("id=? AND state IN ('PUBLISHING','PR_CREATED') AND cancel_requested_at IS NULL", run).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error; err != nil {
			return err
		}
		if err := requireDraftUpdate(tx.Table("publication_operations").Where("run_id=? AND (pr_url IS NULL OR pr_url=?)", run, url).Update("pr_url", url)); err != nil {
			return err
		}
		return tx.Exec(`WITH changed AS (
			UPDATE runs SET state='PR_CREATED',state_version=state_version+1,updated_at=clock_timestamp()
			WHERE id=? AND state='PUBLISHING' AND cancel_requested_at IS NULL RETURNING id,state_version)
			INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
			SELECT gen_random_uuid(),id,'publisher','repository','PR_CREATED',state_version FROM changed`, run).Error
	})
}

func requireDraftUpdate(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return draftpublish.ErrConflict
	}
	return nil
}
