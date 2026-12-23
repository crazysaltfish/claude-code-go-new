package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"claude-code-go/pkg/api"
	"claude-code-go/pkg/appagent"
)

type appChatModel struct {
	webScriptClient
	calls int
}

func (m *appChatModel) CreateMessage(_ context.Context, _ api.MessageRequest) (*api.MessageResponse, error) {
	m.calls++
	return &api.MessageResponse{Content: []api.ContentBlock{{Type: "text", Text: "internal reply"}}}, nil
}

func TestAppChatLifecycle(t *testing.T) {
	model := &appChatModel{}
	s, root, h := webTestServer(t, model)
	s.root.apiClient = model
	agent := newWebAppAgent(s).ForApp("ink", "Ink")
	for i, status := range []string{"已完成", "已停止", "执行失败"} {
		ctx, activity := agent.(appagent.Observer).Begin(context.Background(), "view-a", "改成蓝色")
		if len(s.starts.events) != i+1 {
			t.Fatalf("expected %d starts", i+1)
		}
		data := s.starts.events[i].Data.(map[string]string)
		c := s.chats[data["id"]]
		if c == nil || c == root || data["view"] != "view-a" || data["app"] != "ink" {
			t.Fatal(data)
		}
		t.Cleanup(c.app.cancel)
		activity.Step("正在配色")
		base := "/api/chats/" + c.id + "/"
		if w := webRequest(h, "POST", base+"messages", `{"message":"wait"}`); w.Code != 409 {
			t.Fatal(w.Code)
		}
		var err error
		switch i {
		case 0:
			for range 2 {
				if _, err = agent.Complete(ctx, appagent.Completion{System: "private system", Prompt: "private draft"}); err != nil {
					t.Fatal(err)
				}
			}
		case 1:
			if w := webRequest(h, "POST", base+"stop", "{}"); w.Code != 200 || ctx.Err() == nil {
				t.Fatal("not cancelled")
			}
		case 2:
			err = errors.New("private provider error")
		}
		activity.Finish("蓝色方案", err)
		activity.Finish("duplicate", nil)
		saved, err := s.root.sessionStore.Load(c.id)
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.History) != 2 || len(saved.Messages) != 2 || len(c.app.queryEngine.GetMessages()) != 2 || !strings.Contains(saved.Title, "Ink") {
			t.Fatal(saved)
		}
		record, _ := json.Marshal(saved)
		for _, want := range []string{status, "正在配色", "改成蓝色"} {
			if !strings.Contains(string(record), want) {
				t.Fatal(string(record))
			}
		}
		for _, bad := range []string{"duplicate", "private", "internal reply"} {
			if strings.Contains(string(record), bad) {
				t.Fatal(string(record))
			}
		}
		c.mu.Lock()
		if c.busy || len(c.events) != 4 || c.events[1].Kind != "app_step" || c.events[2].Kind != "app_result" {
			t.Errorf("unexpected events: %v", c.events)
		}
		c.mu.Unlock()
	}
	if len(s.chats) != 4 || model.calls != 2 || len(root.history) != 0 {
		t.Fatalf("chats %d, calls %d", len(s.chats), model.calls)
	}
}
