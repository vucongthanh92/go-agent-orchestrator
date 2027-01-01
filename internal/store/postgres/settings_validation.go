package postgres

import (
	"encoding/json"
	"errors"
	"math"
)

func validateSettings(raw json.RawMessage, system bool) ([]byte, error) {
	var config map[string]any
	if json.Unmarshal(raw, &config) != nil || config == nil {
		return nil, errors.New("expected settings object")
	}
	for key, value := range config {
		switch key {
		case "enabled_profiles":
			profiles, ok := value.([]any)
			if !ok || len(profiles) > 3 {
				return nil, errors.New("invalid enabled profiles")
			}
			seen := map[string]bool{}
			for _, item := range profiles {
				id, ok := item.(string)
				if !ok || (id != "fixture" && id != "codex-primary" && id != "gemini-assistant" && id != "codex-app-server-offline") || seen[id] {
					return nil, errors.New("unknown or repeated profile")
				}
				seen[id] = true
			}
		case "global_concurrency":
			limit, ok := value.(float64)
			if !system || !ok || limit < 1 || limit > 32 || limit != math.Trunc(limit) {
				return nil, errors.New("invalid system concurrency limit")
			}
		default:
			return nil, errors.New("unsupported settings field")
		}
	}
	return json.Marshal(config)
}
