package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"claude-code-go/apps/relay"
	"claude-code-go/internal/agentapps"
	"claude-code-go/internal/types"
	"claude-code-go/internal/utils"
)

type kafkaLagTool struct{ *BaseTool }

func newKafkaLagTool() *kafkaLagTool {
	return &kafkaLagTool{&BaseTool{
		name: "KafkaLag", description: "Read the current project's saved Relay Kafka lag snapshot and simulate capacity. No network or writes. Use Skill kafka-lag for interpretation. If source is 示例 it is synthetic. Omit overrides to use saved plan. ETA -1 means no catch-up, minimum 0 means target unreachable.",
		isEnabled: true, isReadOnly: true,
		inputSchema: types.ToolInputJSONSchema{Type: "object", Properties: map[string]map[string]interface{}{
			"workers":  {"type": "integer", "minimum": 1, "description": "Simulated consumer count (at most partition count)"},
			"capacity": {"type": "integer", "minimum": 1, "description": "Assumed per-consumer messages per second"},
			"minutes":  {"type": "integer", "minimum": 1, "description": "Catch-up target in minutes"},
		}},
	}}
}
func (t *kafkaLagTool) Call(ctx context.Context, args json.RawMessage, tc *types.ToolContext, _ types.CanUseToolFunc, _ *types.Message, _ func(interface{})) (*types.ToolResult, error) {
	var plan relay.Plan
	if err := json.Unmarshal(args, &plan); err != nil {
		return nil, fmt.Errorf("invalid plan: %w", err)
	}
	if tc == nil || tc.Cwd == "" {
		return nil, fmt.Errorf("missing project context")
	}
	data, err := relay.Latest(agentapps.DataDir(tc.Cwd, utils.GetClaudeDataHome(), "relay"), plan)
	if err != nil {
		return nil, err
	}
	return &types.ToolResult{Output: data, ToolUseID: tc.ToolUseId}, nil
}
