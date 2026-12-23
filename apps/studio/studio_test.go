package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"claude-code-go/pkg/appagent"
)

type mockAgent struct {
	appagent.Agent
	input  appagent.Completion
	answer string
}

func (a *mockAgent) Complete(_ context.Context, input appagent.Completion) (string, error) {
	a.input = input
	return a.answer, nil
}

func call(t *testing.T, h http.Handler, method, path, body string, want int) string {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestEditors(t *testing.T) {
	for _, e := range Editors {
		t.Run(e.ID, func(t *testing.T) {
			dir := t.TempDir()
			a := &mockAgent{answer: "```json\n{\"name\":\"proposal\"}\n```"}
			h := e.New(dir, a)
			for _, p := range []string{"/health", "/", "/shell.js", "/" + e.ID + ".js", "/helpers.js", "/style.css"} {
				call(t, h, "GET", p, "", 200)
			}
			const body = `{"revision":"","data":{"name":"manual"}}`
			call(t, h, "PUT", "/document", body, 200)
			call(t, h, "PUT", "/document", body, 409)
			suggestion := call(t, h, "POST", "/suggest", `{"data":{"name":"manual"},"prompt":"change"}`, 200)
			if !strings.Contains(suggestion, "proposal") || !strings.Contains(a.input.Prompt, "manual") || !strings.Contains(a.input.System, e.Instructions) {
				t.Fatal(suggestion, a.input)
			}
			var saved document
			raw := call(t, e.New(dir, nil), "GET", "/document", "", 200)
			if json.Unmarshal([]byte(raw), &saved) != nil || string(saved.Data) != `{"name":"manual"}` || saved.Revision == "" {
				t.Fatalf("preview changed saved data: %s", raw)
			}
			call(t, h, "PUT", "/document", `{"revision":"`+saved.Revision+`","data":{"name":"new"}}`, 200)
			a.answer = "invalid"
			call(t, h, "POST", "/suggest", `{"data":{},"prompt":"change"}`, 502)
			call(t, h, "PUT", "/document", `{"data":null}`, 400)
			call(t, h, "POST", "/suggest", `{"data":{},"prompt":" "}`, 400)
			if strings.Contains(call(t, e.New(t.TempDir(), nil), "GET", "/document", "", 200), "new") {
				t.Fatal("project data leaked")
			}
		})
	}
}
