//go:build darwin || linux

package main

import (
	"encoding/json"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"os"
	"path/filepath"
	"testing"
)

func TestReceiptDurablyPreservesIncompleteOperation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipt.json")
	r := receipt{Config: "pinned", Operations: map[string]operation{"developer": {Status: "STARTED"}}}
	if err := save(path, r); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var restored receipt
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("invalid receipt")
	}
	if restored.Operations["developer"].Status != "STARTED" || restored.Operations["developer"].Usage != nil {
		t.Fatal("ambiguous operation or unknown usage lost")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("receipt permissions", err)
	}
	op := restored.Operations["developer"]
	op.Status = "QUARANTINED"
	restored.Operations["developer"] = op
	restored.Blocked = true
	if err = save(path, restored); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(data, &r) != nil || !r.Blocked || r.Operations["developer"].Status != "QUARANTINED" {
		t.Fatal("quarantine lost")
	}
}

func TestSchemaRetryNeverReplaysAmbiguousOperations(t *testing.T) {
	good := func() receipt {
		return receipt{Blocked: true, Operations: map[string]operation{"test-author": {Status: "STOPPED", SessionID: "synthetic", OutputDigest: hash("wrong shape")}}}
	}
	for _, scenario := range []string{"unknown stop", "provider error", "already retried", "verifier submitted", "verifier intent before crash"} {
		t.Run(scenario, func(t *testing.T) {
			r := good()
			switch scenario {
			case "unknown stop":
				op := r.Operations["test-author"]
				op.Status = "QUARANTINED"
				r.Operations["test-author"] = op
			case "provider error":
				op := r.Operations["test-author"]
				op.OutputDigest = hash("")
				r.Operations["test-author"] = op
			case "already retried":
				r.SchemaRetryUsed = true
			case "verifier intent before crash":
				r.VerifierSubmitted = true
			case "verifier submitted":
				r.Bundle.Checks = []workflow.LiveCheck{{Stopped: false}}
			}
			if allowSchemaRetry(&r, "tests") == nil {
				t.Fatal("unsafe retry accepted")
			}
		})
	}
	r := good()
	if err := allowSchemaRetry(&r, "tests"); err != nil || r.Blocked || !r.SchemaRetryUsed || r.Operations["test-author"].Status != "STOPPED" {
		t.Fatal("stopped output correction lost its evidence", err)
	}
}
