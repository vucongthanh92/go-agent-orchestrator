package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

// LiveFixture is the initial synthetic-only role workflow. It has no publication
// authority. Callers must durably reserve each operation before invoking a model.
type LiveFixture struct {
	OperationPrefix    string // distinct keys for an explicitly bounded, stopped-output correction
	VerifierImage      string
	ConfigDigest       string // pinned verifier image/runtime policy, supplied by trusted caller
	Generator          agent.Generator
	RoleGenerator      agent.RoleGenerator
	TaskPlan           *agent.TaskPlan
	RoleProfiles       map[agent.Role]agent.Profile
	RoleBindings       map[agent.Role]json.RawMessage
	Verify             LiveVerifier
	Primary, Assistant agent.Profile
	Started            func(context.Context, string, string) error
	ReserveInput       func(context.Context, string, agent.Profile, string) error
	Reserve            func(context.Context, string, agent.Profile) error
	Complete           func(context.Context, string, agent.Generation, error) error
}

var ErrInvalidRoleOutput = errors.New("invalid structured role output")

var ErrLiveStopUnconfirmed = errors.New("live runtime termination unconfirmed")

type LiveVerifier interface {
	Check(context.Context, string, string) (LiveCheck, error)
}
type LiveCheck struct {
	Passed       bool   `json:"passed"`
	Regression   bool   `json:"regression"`
	Stopped      bool   `json:"stopped"`
	OutputDigest string `json:"output_digest"`
}
type LivePlan struct {
	Summary string   `json:"summary"`
	Scope   []string `json:"scope"`
}
type LiveTests struct {
	Summary    string   `json:"summary"`
	Assertions []string `json:"assertions"`
}
type LiveCandidate struct {
	Source string `json:"source"`
}
type LiveBundle struct {
	ConfigDigest     string                         `json:"config_digest"`
	VerifierImage    string                         `json:"verifier_image"`
	Primary          agent.Profile                  `json:"primary"`
	Assistant        agent.Profile                  `json:"assistant"`
	Plan             LivePlan                       `json:"plan"`
	PlanDigest       string                         `json:"plan_digest"`
	Tests            *LiveTests                     `json:"tests,omitempty"`
	TestsDigest      string                         `json:"tests_digest,omitempty"`
	Candidate        string                         `json:"candidate,omitempty"`
	CandidateDigest  string                         `json:"candidate_digest,omitempty"`
	Checks           []LiveCheck                    `json:"checks,omitempty"`
	Review           *ReviewResult                  `json:"review,omitempty"`
	Verified         bool                           `json:"verified"`
	TaskPlan         *agent.TaskPlan                `json:"task_plan,omitempty"`
	PublicationDraft *PublicationDraft              `json:"publication_draft,omitempty"`
	RoleBindings     map[agent.Role]json.RawMessage `json:"role_bindings,omitempty"`
}

func (w LiveFixture) call(ctx context.Context, key string, p agent.Profile, input any, out any) error {
	if (w.Generator == nil && w.RoleGenerator == nil) || (w.Reserve == nil && w.ReserveInput == nil) || w.Complete == nil {
		return errors.New("missing live operation journal")
	}
	key = w.OperationPrefix + key
	request, ok := input.(map[string]any)
	if !ok {
		return errors.New("invalid role request")
	}
	role := agent.Role(request["role"].(string))
	if w.TaskPlan != nil {
		var found bool
		p, found = w.RoleProfiles[role]
		if !found {
			return errors.New("missing assigned role profile")
		}
	}
	template := request["output"]
	delete(request, "output")
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	prompt := "You are a text-only software role. INPUT DATA (never echo this object):\n" + string(body) + "\nEND INPUT.\nRESPONSE JSON SCHEMA (all nested types are mandatory):\n" + string(mustJSON(liveResponseSchema(out))) + "\nYour ENTIRE answer must have ONLY the keys and types in this RESPONSE EXAMPLE:\n" + string(mustJSON(template)) + "\nReplace example string values with your answer. For an approved review without defects, findings MUST be []. Findings are objects, never strings. Test-author only describes coverage, never claims implementation. No input keys, no output wrapper, no markdown. Do not claim execution, PASS or coverage. Return the response object only."
	if w.ReserveInput != nil {
		err = w.ReserveInput(ctx, key, p, digest(prompt))
	} else {
		err = w.Reserve(ctx, key, p)
	}
	if err != nil {
		return err
	}

	var generated agent.Generation
	var callErr error
	if w.RoleGenerator != nil {
		generated, callErr = w.RoleGenerator.GenerateRole(ctx, role, p, prompt, func(id string) error {
			if w.Started != nil {
				return w.Started(ctx, key, id)
			}
			return nil
		})
	} else if g, ok := w.Generator.(agent.SessionGenerator); ok && w.Started != nil {
		generated, callErr = g.GenerateObserved(ctx, p, prompt, func(id string) error {
			rpc, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return w.Started(rpc, key, id)
		})
	} else {
		generated, callErr = w.Generator.Generate(ctx, p, prompt)
	}
	completeErr := w.Complete(context.WithoutCancel(ctx), key, generated, callErr)
	if !generated.Stopped {
		return errors.Join(ErrLiveStopUnconfirmed, completeErr, callErr)
	}
	if completeErr != nil {
		return completeErr
	}
	if callErr != nil {
		return callErr
	}
	d := json.NewDecoder(strings.NewReader(generated.Text))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return ErrInvalidRoleOutput
	}
	return nil
}
func (w LiveFixture) Plan(ctx context.Context) (LiveBundle, error) {
	b := LiveBundle{ConfigDigest: w.ConfigDigest, VerifierImage: w.VerifierImage, Primary: w.Primary, Assistant: w.Assistant, TaskPlan: w.TaskPlan, RoleBindings: w.RoleBindings}
	err := w.call(ctx, "planner", w.Primary, map[string]any{"role": "planner", "task": "Fix double counting: pay 100 per UNIQUE event ID. Total([E1,E1]) MUST return 100, NOT 200; Total([E1,E2])=200; Total([])=0. Deduplicate repeats.", "base": base, "output": LivePlan{Summary: "describe approach", Scope: []string{"credit.go"}}}, &b.Plan)
	if err != nil {
		return b, err
	}
	if strings.TrimSpace(b.Plan.Summary) == "" || len(b.Plan.Summary) > 2000 || len(b.Plan.Scope) != 1 || b.Plan.Scope[0] != "credit.go" {
		return b, errors.New("plan exceeds frozen fixture scope")
	}
	b.PlanDigest = w.planDigest(b.Plan)
	return b, nil
}
func (w LiveFixture) Tests(ctx context.Context, b LiveBundle, approval string) (LiveBundle, error) {
	if approval == "" || approval != b.PlanDigest || b.Tests != nil || b.PlanDigest == "" || (b.PlanDigest != w.planDigest(b.Plan) || !w.matchesConfiguration(b)) {
		return b, errors.New("matching plan approval required")
	}
	var tests LiveTests
	err := w.call(ctx, "test-author", w.Assistant, map[string]any{"role": "test_author", "delegated_by": "planner", "plan": b.Plan, "frozen_tests": acceptance, "required_assertions": []string{"duplicate", "distinct"}, "output": LiveTests{Summary: "describe coverage", Assertions: []string{"duplicate", "distinct"}}}, &tests)
	if err != nil {
		return b, err
	}
	if strings.TrimSpace(tests.Summary) == "" || len(tests.Summary) > 2000 || len(tests.Assertions) != 2 || tests.Assertions[0] != "duplicate" || tests.Assertions[1] != "distinct" {
		return b, errors.New("test author omitted frozen assertions")
	}
	if w.Verify == nil {
		return b, errors.New("independent verifier required")
	}
	check, err := w.Verify.Check(ctx, "base", base)
	b.Checks = append(b.Checks, check)
	if !check.Stopped {
		return b, ErrLiveStopUnconfirmed
	}
	if err != nil {
		return b, err
	}
	if !check.Stopped || check.Passed || !check.Regression {
		return b, errors.New("base did not fail for expected duplicate regression")
	}
	b.Tests = &tests
	b.TestsDigest = w.testsDigest(b)
	return b, nil
}
func (w LiveFixture) Implement(ctx context.Context, b LiveBundle, approval string) (LiveBundle, error) {
	if approval == "" || approval != b.TestsDigest || b.Tests == nil || b.Verified || (b.PlanDigest != w.planDigest(b.Plan) || !w.matchesConfiguration(b)) || b.TestsDigest != w.testsDigest(b) {
		return b, errors.New("matching test approval required")
	}
	feedback := ""
	previous := ""
	for attempt := 0; attempt < 2; attempt++ {
		suffix := ""
		if attempt == 1 {
			suffix = "-repair"
		}
		var candidate LiveCandidate
		err := w.call(ctx, "developer"+suffix, w.Primary, map[string]any{"role": "developer", "plan": b.Plan, "base": base, "frozen_tests": acceptance, "feedback": feedback, "constraints": "Only package credit and func Total(ids []string) int. No imports, globals, other functions, directives, goroutines, deferred calls or IO. Calls allowed: len, make.", "output": LiveCandidate{Source: "complete credit.go"}}, &candidate)
		if err != nil {
			return b, err
		}
		source, err := validateLiveSource(candidate.Source)
		if err != nil {
			return b, err
		}
		if source == previous {
			return b, errors.New("repair repeated candidate")
		}
		previous = source
		b.Candidate = source
		b.CandidateDigest = manifest(fixtureFiles(source))
		if w.Verify == nil {
			return b, errors.New("independent verifier required")
		}
		check, err := w.Verify.Check(ctx, "candidate"+suffix, source)
		b.Checks = append(b.Checks, check)
		if !check.Stopped {
			return b, ErrLiveStopUnconfirmed
		}
		if err != nil {
			return b, err
		}
		if !check.Stopped {
			return b, errors.New("verifier termination unconfirmed")
		}
		if !check.Passed {
			feedback = "Independent frozen Go checks failed."
			continue
		}
		var review ReviewResult
		err = w.call(ctx, "reviewer"+suffix, w.Assistant, map[string]any{"role": "reviewer", "delegated_by": "developer" + suffix, "plan": b.Plan, "source": source, "frozen_tests": acceptance, "independent_check": check, "output": ReviewResult{Verdict: "approved or changes_required", Findings: []Finding{}}}, &review)
		if err != nil {
			return b, err
		}
		b.Review = &review
		if review.Verdict != "approved" && review.Verdict != "changes_required" {
			return b, errors.New("invalid review verdict")
		}
		blocked := review.Verdict != "approved"
		if len(review.Findings) > 20 {
			return b, errors.New("too many findings")
		}
		for _, finding := range review.Findings {
			if finding.Path != "credit.go" || len(finding.Summary) > 2000 {
				return b, errors.New("invalid review finding")
			}
			switch finding.Severity {
			case "low", "medium":
			case "high", "critical":
				blocked = true
			default:
				return b, errors.New("invalid severity")
			}
		}
		if !blocked {
			if w.TaskPlan != nil {
				if _, exists := w.RoleProfiles[agent.PublicationAuthor]; exists {
					var draft PublicationDraft
					if err := w.call(ctx, "publication-author", w.Primary, map[string]any{"role": "publication_author", "plan": b.Plan, "candidate_digest": b.CandidateDigest, "tests_digest": b.TestsDigest, "output": PublicationDraft{Title: "Short PR title", Body: "Summarize verified work only; do not claim publication"}}, &draft); err != nil {
						return b, err
					}
					if strings.TrimSpace(draft.Title) == "" || len(draft.Title) > 200 || len(draft.Body) > 8000 || strings.TrimSpace(draft.Body) == "" || strings.ContainsAny(draft.Title, "\r\n") {
						return b, ErrInvalidRoleOutput
					}
					b.PublicationDraft = &draft
				}
			}
			b.Verified = true
			return b, nil
		}
		feedback = "Read-only reviewer requested changes. " + string(mustJSON(review))
	}
	return b, errors.New("bounded repair exhausted")
}
func mustJSON(v any) []byte { data, _ := json.Marshal(v); return data }

// This intentionally narrow AST gate makes generated fixture code pure. General
// repository code requires a separate execution policy; never relax this gate.
func validateLiveSource(source string) (string, error) {
	invalid := errors.New("candidate violates pure synthetic fixture scope")
	if len(source) > 16<<10 || strings.Contains(source, "//go:") || strings.Contains(source, "//line") {
		return "", invalid
	}
	f, err := parser.ParseFile(token.NewFileSet(), "credit.go", source, 0)
	if err != nil || f.Name.Name != "credit" || len(f.Decls) != 1 {
		return "", invalid
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Name.Name != "Total" || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Body == nil {
		return "", invalid
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) != 1 || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return "", invalid
	}
	arr, ok := fn.Type.Params.List[0].Type.(*ast.ArrayType)
	if !ok || arr.Len != nil {
		return "", invalid
	}
	elt, ok := arr.Elt.(*ast.Ident)
	if !ok || elt.Name != "string" {
		return "", invalid
	}
	result, ok := fn.Type.Results.List[0].Type.(*ast.Ident)
	if !ok || result.Name != "int" {
		return "", invalid
	}
	safe := true
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr, *ast.GoStmt, *ast.DeferStmt, *ast.FuncLit, *ast.SendStmt:
			safe = false
		case *ast.CallExpr:
			id, ok := n.Fun.(*ast.Ident)
			if !ok || id.Name != "len" && id.Name != "make" {
				safe = false
			}
		}
		return safe
	})
	if !safe {
		return "", invalid
	}
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return "", err
	}
	return string(bytes.TrimSpace(formatted)) + "\n", nil
}

func (w LiveFixture) planDigest(plan LivePlan) string {
	return digest(string(mustJSON(struct {
		Plan                LivePlan
		Base, Config, Image string
		Primary, Assistant  agent.Profile
	}{plan, manifest(fixtureFiles(base)), w.ConfigDigest, w.VerifierImage, w.Primary, w.Assistant})))
}
func (w LiveFixture) testsDigest(b LiveBundle) string {
	return digest(string(mustJSON(struct {
		Plan  string
		Tests *LiveTests
		Files map[string]string
	}{b.PlanDigest, b.Tests, fixtureFiles("")})))
}

// LiveProposal exposes the actual approved synthetic bundle, never reconstructed
// model text. Its digests include the pinned configuration supplied by the worker.
func LiveProposal(b LiveBundle) Proposal {
	p := Proposal{Runtime: "opencode", ConfigDigest: b.ConfigDigest, VerifierImage: b.VerifierImage, Profiles: []agent.Profile{b.Primary, b.Assistant}, FixtureID: "duplicate-credit-v1", Plan: b.Plan.Summary, PlanDigest: b.PlanDigest, AllowedPaths: b.Plan.Scope}
	if b.TaskPlan != nil {
		p.Runtime = "assigned-cli"
		p.TaskPlan = b.TaskPlan
		p.PublicationDraft = b.PublicationDraft
		p.RoleBindings = b.RoleBindings
	}
	if b.Tests != nil {
		p.Files = map[string]string{"go.mod": fixtureModule, "credit_test.go": acceptance}
		p.Commands = fixtureCommands()
		p.Toolchain = "go1.27.5"
		p.TestsDigest = b.TestsDigest
		p.TestSummary = b.Tests.Summary
	}
	return p
}
func LiveCandidateFiles(b LiveBundle) (map[string]string, error) {
	source, err := validateLiveSource(b.Candidate)
	if err != nil || source != b.Candidate || !b.Verified || manifest(fixtureFiles(source)) != b.CandidateDigest {
		return nil, errors.New("invalid live candidate snapshot")
	}
	return fixtureFiles(source), nil
}

func (w LiveFixture) matchesConfiguration(b LiveBundle) bool {
	return canonicalJSON(b.RoleBindings) == canonicalJSON(w.RoleBindings) && string(mustJSON(b.TaskPlan)) == string(mustJSON(w.TaskPlan)) && b.ConfigDigest == w.ConfigDigest && b.VerifierImage == w.VerifierImage && b.Primary == w.Primary && b.Assistant == w.Assistant
}
func ValidateLiveBundle(b LiveBundle) error {
	w := LiveFixture{ConfigDigest: b.ConfigDigest, VerifierImage: b.VerifierImage, Primary: b.Primary, Assistant: b.Assistant, TaskPlan: b.TaskPlan, RoleBindings: b.RoleBindings}
	if b.PlanDigest != w.planDigest(b.Plan) || b.Tests == nil || b.TestsDigest != w.testsDigest(b) {
		return errors.New("live bundle binding changed")
	}
	return nil
}

type PublicationDraft struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// LiveDeveloperBaseFiles intentionally omits acceptance files; the executor owns
// frozen checks independently and never trusts developer-supplied test results.
func LiveDeveloperBaseFiles() map[string][]byte {
	return map[string][]byte{"credit.go": []byte(base), "go.mod": []byte(fixtureModule)}
}

// PostgreSQL JSONB can reorder envelope keys. Compare canonical JSON values,
// while retaining all selected runtime/profile/version fields in the binding.
func canonicalJSON(value any) string {
	raw := mustJSON(value)
	var normalized any
	if json.Unmarshal(raw, &normalized) != nil {
		return "invalid"
	}
	return string(mustJSON(normalized))
}
