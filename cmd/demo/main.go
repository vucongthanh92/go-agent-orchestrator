package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

func main() {
	scenario := flag.String("scenario", "success", "success or timeout")
	approve := flag.Bool("approve-fixture", false, "approve the built-in synthetic plan and acceptance check only")
	flag.Parse()
	if (*scenario != "success" && *scenario != "timeout") || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "expected --scenario success or timeout")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	report := workflow.Demo(ctx, *scenario, *approve)
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if report.State != "READY_FOR_PR" && !(*scenario == "timeout" && report.Reason == "TIMEOUT") {
		os.Exit(1)
	}
}
