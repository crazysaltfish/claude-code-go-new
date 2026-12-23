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
			a := &mockAgent{answer: map[string]string{
				"ink":   `{"title":"proposal","subtitle":"","date":"","art":"wave","colors":["#111111","#222222","#333333","#444444"],"seed":8,"density":5}`,
				"pulse": `{"name":"proposal","bpm":104,"swing":0,"tracks":["1001000010000100","0000100000001000","1010101110101010","0000100000001010","1001000010100100","0010000100000010"]}`,
				"prism": `{"title":"proposal","options":["A","B"],"criteria":[{"label":"时间","weight":2,"scores":[1,2]},{"label":"成本","weight":4,"scores":[4,6]}]}`,
			}[e.ID]}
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
			a.answer = `{"title":"invalid parameters"}`
			call(t, h, "POST", "/suggest", `{"data":{},"prompt":"change"}`, 502)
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
