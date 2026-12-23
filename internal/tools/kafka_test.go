package tools

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"claude-code-go/apps/relay"
	"claude-code-go/internal/agentapps"
	"claude-code-go/internal/types"
)

func TestRelaySharedProject(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_DATA_HOME", home)
	reg := NewToolRegistry()
	tc := &types.ToolContext{Cwd: cwd}
	run := func(name, args string) any {
		t.Helper()
		tool, ok := reg.Get(name)
		if !ok || !tool.IsEnabled() || !tool.IsReadOnly(nil) {
			t.Fatal(name)
		}
		result, err := tool.Call(t.Context(), json.RawMessage(args), tc, nil, nil, nil)
		if err != nil || result.Error != nil {
			t.Fatal(result, err)
		}
		return result.Output
	}
	if run("Skill", `{"skill_name":"kafka-lag"}`) != relay.Skill {
		t.Fatal("skill mismatch")
	}
	h := relay.New(agentapps.DataDir(cwd, home, "relay"), nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/hot", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	read := func() relay.Report { return run("KafkaLag", `{"workers":8}`).(map[string]any)["report"].(relay.Report) }
	if read().Minimum != 0 {
		t.Fatal("tool did not use UI snapshot")
	}
	tc.Cwd = t.TempDir()
	if read().Minimum != 4 {
		t.Fatal("snapshot leaked into unrelated project")
	}
}
