// Command worker runs the PostgreSQL-backed worker loop.
package main

import (
	"context"
	"errors"
	"flag"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/orchestration"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func main() {
	id := flag.String("worker-id", "", "unique worker instance identifier")
	once := flag.Bool("once", false, "attempt one claim, then exit")
	handoff := flag.Bool("handoff-only", false, "explicitly send claimed runs to NEEDS_HUMAN")
	recovery := flag.Bool("runner-recovery-only", false, "reconcile the isolated RunnerManager journal without claiming runs")
	dispatch := flag.Bool("appliance-runner-dispatch", false, "dispatch the approved offline fixture through RunnerManager")
	fixture := flag.Bool("fixture-workflow", false, "run the deterministic duplicate-credit workflow with team quotas")
	assigned := flag.String("assigned-cli-config", "", "trusted task-role CLI configuration; enables assigned workflow")
	live := flag.Bool("live-workflow", false, "explicitly enable billed synthetic OpenCode workflow")
	binary := flag.String("opencode", "/opt/homebrew/bin/opencode", "absolute pinned OpenCode binary")
	gemini := flag.String("gemini-model", "gemini-3.6-flash", "explicit Gemini model ID, no fallback; minimal variant")
	home := flag.String("credential-home", "", "trusted helper credential HOME (never mounted in verifier)")
	image := flag.String("verifier-image", "", "locally available verifier image by digest")
	root := flag.String("runner-state-dir", "", "absolute private durable sandbox journal root")
	flag.Parse()
	modes := 0
	for _, enabled := range []bool{*handoff, *recovery, *dispatch, *fixture, *live, *assigned != ""} {
		if enabled {
			modes++
		}
	}
	if modes != 1 {
		slog.Error("select exactly one of --handoff-only, --runner-recovery-only, --appliance-runner-dispatch, --fixture-workflow, --live-workflow or --assigned-cli-config")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if *recovery {
		err = runRecovery(ctx, *root, *image, *once)
	} else if *dispatch {
		err = runApplianceDispatch(ctx, *id, *root, *image, *once)
	} else {
		err = run(ctx, *id, *once, *fixture, liveOptions{Enabled: *live, Binary: *binary, Home: *home, Image: *image, Root: *root, Gemini: *gemini, AssignedConfig: *assigned})
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

type liveOptions struct {
	AssignedConfig                    string
	Enabled                           bool
	Binary, Home, Image, Root, Gemini string
}

func run(ctx context.Context, id string, once bool, fixture bool, live liveOptions) error {
	if live.Enabled {
		if !filepath.IsAbs(live.Binary) || !filepath.IsAbs(live.Home) || !filepath.IsAbs(live.Root) {
			return errors.New("live worker requires absolute binary, credential HOME and runner state paths")
		}
		if _, err := opencode.RunArgs("google/"+live.Gemini+"#minimal", "validate"); err != nil {
			return err
		}
	}
	dsn := os.Getenv("DATABASE_URL")
	if id == "" || dsn == "" {
		return errors.New("worker requires --worker-id and DATABASE_URL")
	}
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer closeDB()
	if _, err := (postgres.Leases{DB: db}).QuarantineExpired(ctx); err != nil {
		return err
	}
	w := worker.Worker{Store: postgres.Leases{DB: db, EnforceQuota: fixture || live.Enabled || live.AssignedConfig != ""}, ID: id, LeaseSeconds: 30, Heartbeat: 10 * time.Second}
	var step worker.Step = func(_ context.Context, run worker.Claim) (string, error) {
		slog.Info("run requires human handling", "run_id", run.ID, "state", run.State)
		return "NEEDS_HUMAN", nil
	}
	if fixture {
		step = (postgres.FixturePipeline{DB: db, WorkerID: id}).Execute
	}
	if live.Enabled {
		docker, err := exec.LookPath("docker")
		if err != nil {
			return err
		}
		m, err := sandbox.New(live.Root, docker, live.Image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
		if err != nil {
			return err
		}
		primary, assistant := workflow.LiveProfiles()
		assistant.Model.ID = live.Gemini
		step = (postgres.LivePipeline{DB: db, WorkerID: id, Workflow: workflow.LiveFixture{VerifierImage: live.Image, ConfigDigest: workflow.LiveConfigurationFor(live.Image, primary, assistant), Primary: primary, Assistant: assistant, Generator: opencode.Generator{Binary: live.Binary, CredentialHome: live.Home, Timeout: 90 * time.Second}}, Verifier: func(observer workflow.VerificationObserver) workflow.LiveVerifier {
			return workflow.SandboxVerifier{Manager: m, Observer: observer}
		}}).Execute
	}
	if live.AssignedConfig != "" {
		config, err := orchestration.LoadAssigned(live.AssignedConfig)
		if err != nil {
			return err
		}
		docker, err := exec.LookPath("docker")
		if err != nil {
			return err
		}
		factory, manager, err := orchestration.BuildAssigned(config, live.Root, docker, live.Image)
		if err != nil {
			return err
		}
		step = (postgres.LivePipeline{DB: db, WorkerID: id, Assigned: factory, Verifier: func(o workflow.VerificationObserver) workflow.LiveVerifier {
			return workflow.SandboxVerifier{Manager: manager, Observer: o}
		}}).Execute
	}
	for {
		found, err := w.RunOnce(ctx, step)
		if err != nil || once {
			return err
		}
		if !found {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
}
