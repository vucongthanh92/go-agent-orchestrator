// Command runner-demo exercises the isolated runner with a synthetic workload.
// It does not invoke a model, use the DB or grant publication authorization.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

func main() {
	image := flag.String("image", "", "trusted local digest-pinned image")
	root := flag.String("state-dir", "", "absolute private journal directory")
	id := flag.String("job-id", "", "unique attempt ID (generated if omitted)")
	scenario := flag.String("scenario", "success", "success or cancel")
	reconcile := flag.Bool("reconcile", false, "only reconcile the existing job-id; never execute it again")
	flag.Parse()
	if (*scenario != "success" && *scenario != "cancel") || (*reconcile && *id == "") {
		fmt.Fprintln(os.Stderr, "invalid scenario or missing reconciliation job ID")
		os.Exit(2)
	}
	binary, err := exec.LookPath("docker")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Docker unavailable")
		os.Exit(1)
	}
	m, err := sandbox.New(*root, binary, *image, sandbox.DefaultLimits())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var result sandbox.Result
	if *reconcile {
		result, err = m.Reconcile(ctx, *id)
	} else {
		if *id == "" {
			nonce := make([]byte, 16)
			if _, err := rand.Read(nonce); err != nil {
				fmt.Fprintln(os.Stderr, "ID generation failed")
				os.Exit(1)
			}
			*id = "demo-" + hex.EncodeToString(nonce)
		}
		fmt.Fprintln(os.Stderr, "runner job:", *id)
		job := sandbox.Job{ID: *id, Files: map[string][]byte{"credit.go": []byte("fixture")}, Argv: []string{"/bin/sh", "-c", "printf candidate > /workspace/credit.go"}}
		if *scenario == "cancel" {
			job.Argv = []string{"/bin/sh", "-c", "(sleep 60; printf late > /workspace/late) >/dev/null 2>&1 & printf STARTED; wait"}
			var output strings.Builder
			job.OnOutput = func(p []byte) {
				output.Write(p)
				if strings.Contains(output.String(), "STARTED") {
					cancel()
				}
			}
		}
		result, err = m.Run(ctx, job)
	}
	_ = json.NewEncoder(os.Stdout).Encode(result)
	if err != nil && !(*scenario == "cancel" && errors.Is(err, context.Canceled) && result.Stopped && !result.Quarantined) {
		fmt.Fprintln(os.Stderr, "runner needs human handling:", err)
		os.Exit(1)
	}
}
