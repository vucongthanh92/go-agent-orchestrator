// Package orchestration composes role routing with the fixture workflow. It
// contains no credentials or publication authority.
package orchestration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/routing"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

func AssignedFactory(router *routing.Router, developers map[string]routing.Developer, image string) func(context.Context, agent.PlanSnapshot) (workflow.LiveFixture, error) {
	return func(ctx context.Context, snapshot agent.PlanSnapshot) (workflow.LiveFixture, error) {
		dispatch, err := router.PrepareTask(ctx, snapshot, developers)
		if err != nil {
			return workflow.LiveFixture{}, err
		}
		profiles := dispatch.Profiles()
		plan := snapshot.Plan()
		raw, _ := json.Marshal([]any{dispatch.Digest(), image, runtime.Version(), workflow.LiveProtocolVersion, "assigned-cli-v1"})
		sum := sha256.Sum256(raw)
		return workflow.LiveFixture{ConfigDigest: hex.EncodeToString(sum[:]), VerifierImage: image, Primary: profiles[agent.Developer], Assistant: profiles[agent.Reviewer], TaskPlan: &plan, RoleProfiles: profiles, RoleGenerator: dispatch, RoleBindings: dispatch.Bindings()}, nil
	}
}
