// Command codex-offline-fixture starts the synthetic Responses server on
// loopback and runs the given bridge command against it. Offline images only.
package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex/offlinefixture"
)

func main() {
	if err := run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(max(exit.ExitCode(), 1))
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run() error {
	encoded := flag.String("script-base64", "", "synthetic model script")
	flag.Parse()
	raw, err := base64.StdEncoding.DecodeString(*encoded)
	if err != nil {
		return err
	}
	var script offlinefixture.Script
	if err := json.Unmarshal(raw, &script); err != nil {
		return err
	}
	if flag.NArg() == 0 {
		return errors.New("bridge command required after --")
	}
	server := httptest.NewServer(&offlinefixture.Server{Script: script})
	defer server.CloseClientConnections()
	args := append(flag.Args()[1:], "-endpoint", server.URL+"/v1")
	cmd := exec.Command(flag.Arg(0), args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
