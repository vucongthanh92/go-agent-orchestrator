//go:build darwin || linux

package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/modelchannel"
)

// RunOfflineAPICandidate exercises the regular acceptance gates with an offline
// Responses adapter in place of a CLI. It is not an appliance dispatch mode.
func (s Service) RunOfflineAPICandidate(ctx context.Context, f Frozen, profile execution.Profile, base checkout.Workspace, proof Evidence, channel *modelchannel.Channel, reviewer Reviewer) (checkout.Workspace, CandidateEvidence, error) {
	if channel == nil || channel.Binding().RunID != f.binding.RunID || channel.Binding().Role != agent.Developer {
		return checkout.Workspace{}, CandidateEvidence{}, modelchannel.ErrBinding
	}
	candidate, evidence, err := s.RunCandidate(ctx, f, profile, base, proof, offlineAPIDeveloper{channel, f}, reviewer)
	// This channel belongs to one acceptance invocation.
	channel.Pause()
	return candidate, evidence, err
}

type offlineAPIDeveloper struct {
	channel *modelchannel.Channel
	frozen  Frozen
}
type apiEdit struct {
	Path     *string `json:"path"`
	Contents *string `json:"contents"`
}

func (d offlineAPIDeveloper) Propose(ctx context.Context, input CandidateInput, feedback string) (Development, error) {
	type file struct {
		Path     string  `json:"path"`
		Contents *string `json:"contents"`
	}
	files := make([]file, 0, len(d.frozen.changePaths))
	for _, name := range d.frozen.changePaths {
		entry := file{Path: name}
		if data, ok := input.File(name); ok {
			text := string(data)
			entry.Contents = &text
		}
		files = append(files, entry)
	}
	prompt, err := json.Marshal(struct {
		Task        string `json:"instruction"`
		BaseSHA     string `json:"base_sha"`
		InputDigest string `json:"input_digest"`
		PlanDigest  string `json:"plan_digest"`
		Files       []file `json:"approved_files"`
		Feedback    string `json:"feedback,omitempty"`
	}{"Return complete replacements for approved files only.", d.frozen.binding.BaseSHA, input.Digest(), d.frozen.planDigest, files, feedback})
	if err != nil {
		return Development{Stopped: true}, err
	}
	reply, err := d.channel.ProposeEdits(ctx, d.channel.Binding(), string(prompt))
	if err != nil {
		return Development{Stopped: !errors.Is(err, agent.ErrStopUnconfirmed)}, err
	}
	development, err := decodeEditResponse(reply.Body)
	if err != nil {
		return development, err
	}
	seen := make(map[string]bool, len(development.Edits))
	for _, edit := range development.Edits {
		if seen[edit.Path] || !slices.Contains(d.frozen.changePaths, edit.Path) {
			return Development{Stopped: true}, ErrCandidateScope
		}
		seen[edit.Path] = true
	}
	return development, nil
}

func decodeEditResponse(raw []byte) (Development, error) {
	var envelope struct {
		Status string `json:"status"`
		Output []struct {
			Type    string
			Role    string
			Content []struct{ Type, Text string }
		} `json:"output"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Status != "completed" {
		// We require terminal evidence before releasing an ambiguous request.
		return Development{}, modelchannel.ErrResponse
	}
	result := Development{Stopped: true}
	var payload string
	for _, item := range envelope.Output {
		if item.Type == "reasoning" {
			continue
		}
		if item.Type != "message" || item.Role != "assistant" || len(item.Content) != 1 || item.Content[0].Type != "output_text" || payload != "" ||
			strings.TrimSpace(item.Content[0].Text) == "" {
			return result, modelchannel.ErrResponse
		}
		payload = item.Content[0].Text
	}
	var proposal struct {
		Edits []apiEdit `json:"edits"`
	}
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&proposal) != nil || decoder.Decode(new(any)) != io.EOF || len(proposal.Edits) < 1 || len(proposal.Edits) > 50 {
		return result, modelchannel.ErrResponse
	}
	for _, edit := range proposal.Edits {
		if edit.Path == nil || edit.Contents == nil || strings.ContainsRune(*edit.Contents, 0) {
			return Development{Stopped: true}, modelchannel.ErrResponse
		}
		result.Edits = append(result.Edits, Edit{Path: *edit.Path, Contents: []byte(*edit.Contents)})
	}
	return result, nil
}
