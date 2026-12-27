package workflow

// These schemas describe the existing decoder and semantic gates. They guide
// model output; they never replace independent validation or unwrap a response.
func liveResponseSchema(out any) any {
	text := func(max int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": max}
	}
	object := func(properties map[string]any, required []string) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required}
	}
	switch out.(type) {
	case *LivePlan:
		return object(map[string]any{"summary": text(2000), "scope": map[string]any{"type": "array", "minItems": 1, "maxItems": 1, "items": map[string]any{"const": "credit.go"}}}, []string{"summary", "scope"})
	case *LiveTests:
		return object(map[string]any{"summary": text(2000), "assertions": map[string]any{"type": "array", "minItems": 2, "maxItems": 2, "prefixItems": []any{map[string]any{"const": "duplicate"}, map[string]any{"const": "distinct"}}}}, []string{"summary", "assertions"})
	case *PublicationDraft:
		return object(map[string]any{"title": text(200), "body": text(8000)}, []string{"title", "body"})
	case *LiveCandidate:
		return object(map[string]any{"source": text(16384)}, []string{"source"})
	case *ReviewResult:
		finding := object(map[string]any{"severity": map[string]any{"enum": []string{"low", "medium", "high", "critical"}}, "path": map[string]any{"const": "credit.go"}, "summary": text(2000)}, []string{"severity", "path", "summary"})
		return object(map[string]any{"verdict": map[string]any{"enum": []string{"approved", "changes_required"}}, "findings": map[string]any{"type": "array", "maxItems": 20, "items": finding, "description": "Only actionable defects as objects. If there are no defects return an empty array. Never strings or praise."}}, []string{"verdict", "findings"})
	default:
		return nil
	}
}

const LiveProtocolVersion = "live-fixture-v3"
