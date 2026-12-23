package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"claude-code-go/pkg/appagent"
)

func TestCapacityByWorker(t *testing.T) {
	p := Plan{Workers: 2, Capacity: 500, Minutes: 10}
	a, err := demo(false).Analyze(p)
	if err != nil || a.Current.ETA != -1 || a.Minimum != 4 || a.Lag != 118000 || a.Current.Remaining != 209800 {
		t.Fatal(a, err)
	}
	p.Workers = a.Minimum
	b, _ := demo(false).Analyze(p)
	if b.Current.ETA != 298 || b.Current.Remaining != 0 || b.Current.Curve[0] != b.Lag || b.Current.Curve[30] != 0 {
		t.Fatal(b)
	}
	p.Workers = 8
	h, _ := demo(true).Analyze(p)
	if h.Minimum != 0 || h.Current.ETA != -1 || h.Current.Bottleneck != 3 || h.Hot.ID != 3 {
		t.Fatal(h)
	}
	p.Workers++
	if _, err = demo(false).Analyze(p); err == nil {
		t.Fatal("excess workers accepted")
	}
}

const first = "GROUP TOPIC PARTITION CURRENT-OFFSET LOG-END-OFFSET LAG CONSUMER-ID HOST CLIENT-ID\nprivate-group private-topic 1 10 30 20 consumer-a /10.0.0.1 a\nprivate-group private-topic 0 5 9 4 consumer-a"
const second = "private-group private-topic 0 10 15 5 consumer-a\nprivate-group private-topic 1 30 80 50 consumer-b"

func TestSamples(t *testing.T) {
	a, err := parse(first, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := parse(second, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := compare(a, b, 10, "test")
	if err != nil || s.Observed != 2 || s.Parts[0].ID != 0 || s.Parts[1].Lag != 50 || s.Parts[1].In != 5 || s.Parts[1].Out != 2 {
		t.Fatal(s, err)
	}
	for _, raw := range []string{"", "g t 1 - 3 -", "g t 1 3 5 9", first + "\n" + second, first + "\ng x 2 0 5 5"} {
		if _, err := parse(raw, ""); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err := compare(b, a, 10, "test"); err == nil {
		t.Fatal("offset rollback accepted")
	}
	if _, err := compare(a, b, 0, "test"); err == nil {
		t.Fatal("invalid duration accepted")
	}
}

type mock struct {
	appagent.Agent
	prompts          []string
	steps            []string
	starts, finishes int
	bad              bool
}

func (m *mock) Begin(ctx context.Context, view, prompt string) (context.Context, appagent.Activity) {
	m.starts++
	return ctx, m
}
func (m *mock) Step(s string)            { m.steps = append(m.steps, s) }
func (m *mock) Finish(s string, e error) { m.finishes++ }
func (m *mock) Complete(ctx context.Context, c appagent.Completion) (string, error) {
	m.prompts = append(m.prompts, c.Prompt)
	if m.bad {
		return `{"diagnosis":"invalid","plans":[{"workers":7,"capacity":45},{"workers":2,"capacity":6}]}`, nil
	}
	if len(m.prompts) == 1 {
		return `{"diagnosis":"积压","plans":[{"workers":1,"capacity":7},{"workers":2,"capacity":8}]}`, nil
	}
	return `{"pick":1,"reason":"更快","verify":"监控位点","rollback":"恢复并发"}`, nil
}
func call(t *testing.T, h http.Handler, action string, in any, want int) response {
	t.Helper()
	method := "POST"
	if action == "state" {
		method = "GET"
	}
	b, _ := json.Marshal(in)
	req := httptest.NewRequest(method, "/api/"+action, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %d %s", action, w.Code, w.Body.String())
	}
	var r response
	if want == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
	}
	return r
}
func TestReviewAndIsolation(t *testing.T) {
	t.Setenv("RELAY_KAFKA_CLI", "")
	dir := t.TempDir()
	m := &mock{}
	h := New(dir, m)
	call(t, h, "sample", request{}, 400)
	call(t, h, "import", map[string]string{"actor": "other"}, 400)
	d := call(t, h, "import", request{Before: first, After: second, Seconds: 10}, 200)
	if d.Actor == "" || d.Actor != d.Log[0].Actor || d.Live || d.Report.Lag != 55 {
		t.Fatal(d)
	}
	call(t, h, "save", request{Plan: d.Plan}, 409)
	in := request{Revision: d.Revision, Plan: Plan{2, 6, 10}}
	result := call(t, h, "review", in, 200)
	if result.Review == nil || result.Review.Pick != 1 || len(m.prompts) != 2 || m.starts != 1 || m.finishes != 1 || len(m.steps) != 4 || !strings.Contains(m.prompts[1], "choices") {
		t.Fatal(result, m)
	}
	stored := call(t, New(dir, m), "state", nil, 200)
	if stored.Plan != d.Plan || stored.Revision != 2 {
		t.Fatal("review overwrote plan", stored)
	}
	_, file, _ := identity()
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-group", "private-topic", "consumer-a", "10.0.0.1"} {
		if strings.Contains(string(raw)+strings.Join(m.prompts, ""), secret) {
			t.Fatalf("identifier leaked: %s", secret)
		}
	}
	if strings.Contains(strings.Join(m.prompts, ""), `"actor"`) {
		t.Fatal("identity in model input")
	}
	m.bad = true
	in.Revision = 2
	call(t, h, "review", in, 502)
	if len(m.prompts) != 3 || m.finishes != 2 {
		t.Fatal("invalid proposal reached review")
	}
	call(t, h, "save", in, 200)
	next, _ := Latest(dir, Plan{Workers: 1})
	if next["report"].(Report).Current.Workers != 1 || next["revision"] != 3 {
		t.Fatal(next)
	}
	if other := call(t, New(t.TempDir(), nil), "state", nil, 200); other.Revision != 0 {
		t.Fatal("cross-project read")
	}
}

func TestReadOnlyCommand(t *testing.T) {
	dir := t.TempDir()
	cmd := filepath.Join(dir, "kafka-sample")
	script := `#!/bin/sh
test "$*" = "--bootstrap-server node --command-config /trusted/config --describe --group selected" || exit 2
test -z "$OPENAI_API_KEY" || exit 3
echo "selected events 0 7 9 2 consumer"
echo "selected other 0 2 8 6 consumer"
`
	if err := os.WriteFile(cmd, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "test-only")
	target := target{cmd, "node", "selected", "events", "/trusted/config"}
	sample, err := target.read(t.Context())
	if err != nil || len(sample.offsets) != 1 || sample.topic != "events" {
		t.Fatal(sample, err)
	}
}
