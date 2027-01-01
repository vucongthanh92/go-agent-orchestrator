package modelchannel

import (
	"context"
	"encoding/json"
)

var editSchema = json.RawMessage(`{
  "type":"object", "additionalProperties":false, "required":["edits"],
  "properties":{"edits":{"type":"array","items":{
    "type":"object","additionalProperties":false,"required":["path","contents"],
    "properties":{"path":{"type":"string"},"contents":{"type":"string"}}
  }}}
}`)

// ProposeEdits sends one bounded, tool-free Responses request to the fixture.
// The caller must validate the response and enforce workspace permissions.
func (c *Channel) ProposeEdits(ctx context.Context, b Binding, input string) (Reply, error) {
	if c.route != responsesPath {
		return Reply{}, ErrBinding
	}
	return c.exchange(ctx, b, input, func(operation string) ([]byte, error) {
		return json.Marshal(map[string]any{
			"model": b.Model.ID, "input": input,
			"store": false, "tool_choice": "none", "tools": []any{}, "max_output_tokens": 4096,
			"metadata": map[string]string{"run_id": b.RunID, "role": string(b.Role), "profile_id": b.ProfileID, "operation_id": operation},
			"text": map[string]any{"format": map[string]any{
				"type": "json_schema", "name": "developer_edits", "strict": true, "schema": editSchema,
			}},
		})
	})
}
