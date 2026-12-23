package relay

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"claude-code-go/pkg/appagent"
)

//go:embed ui
var assets embed.FS

type request struct {
	Revision int    `json:"revision"`
	Plan     Plan   `json:"plan"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Seconds  int    `json:"seconds"`
}
type response struct {
	state
	Actor  string  `json:"actor"`
	Live   bool    `json:"live"`
	Report Report  `json:"report"`
	Review *review `json:"review,omitempty"`
}

func New(dir string, agent appagent.Agent) http.Handler {
	mux := http.NewServeMux()
	ui, _ := fs.Sub(assets, "ui")
	mux.Handle("GET /", http.FileServerFS(ui))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	var mu sync.Mutex
	busy := make(chan struct{}, 1)
	target := configured()
	handle := func(w http.ResponseWriter, r *http.Request) {
		actor, _, err := identity()
		if err != nil {
			http.Error(w, err.Error(), 403)
			return
		}
		action := r.PathValue("action")
		var in request
		if r.Method == "POST" {
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
			dec.DisallowUnknownFields()
			if r.Header.Get("Content-Type") != "application/json" || dec.Decode(&in) != nil {
				http.Error(w, "参数无效或快照超过 2 MiB", 400)
				return
			}
		}
		mu.Lock()
		d, err := load(dir)
		mu.Unlock()
		if err != nil {
			http.Error(w, "无法读取当前用户的推演记录", 500)
			return
		}
		if action != "" && in.Revision != d.Revision {
			http.Error(w, "其他窗口已更新，请刷新后重试", 409)
			return
		}
		if action == "sample" || action == "review" {
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				http.Error(w, "已有采样或诊断在执行", 409)
				return
			}
		}
		var log string
		var result *review
		var trace appagent.Activity
		switch action {
		case "":
		case "normal", "hot":
			d.Snapshot = demo(action == "hot")
			d.Plan = Plan{2, 500, 10}
			log = d.Snapshot.Source
		case "import", "sample":
			if action == "sample" {
				d.Snapshot, err = target.collect(r.Context())
			} else {
				var a, b sample
				a, err = parse(in.Before, "")
				if err == nil {
					b, err = parse(in.After, "")
				}
				if err == nil {
					d.Snapshot, err = compare(a, b, float64(in.Seconds), "导入 · 位点快照")
				}
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			d.Snapshot.Captured = time.Now().UTC().Format(time.RFC3339)
			d.Plan.Workers = max(1, d.Snapshot.Observed)
			log = d.Snapshot.Source
		case "simulate", "save", "review":
			d.Plan = in.Plan
			if err = d.Snapshot.Validate(d.Plan); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if action == "save" {
				log = fmt.Sprintf("保存推演 · %d 实例 × %d 条/秒 · %d 分钟", d.Plan.Workers, d.Plan.Capacity, d.Plan.Minutes)
			}
			if action == "review" {
				if agent == nil {
					http.Error(w, "工作区模型未连接", 503)
					return
				}
				prompt := fmt.Sprintf("分析 Kafka 积压（%s），比较 %d 分钟内追平的方案", d.Snapshot.Source, d.Plan.Minutes)
				ctx, activity := appagent.Begin(r, agent, prompt)
				v, e := diagnose(ctx, agent, activity, d)
				if e != nil {
					stopped := ctx.Err() != nil
					activity.Finish("", e)
					if stopped {
						http.Error(w, "已停止诊断", 409)
					} else {
						http.Error(w, e.Error(), 502)
					}
					return
				}
				trace = activity
				result = &v
				log = "AI 诊断 · 两组候选已复算"
			}
		default:
			http.NotFound(w, r)
			return
		}
		report, err := d.Snapshot.Analyze(d.Plan)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if log != "" {
			mu.Lock()
			defer mu.Unlock()
			current, e := load(dir)
			if e != nil || current.Revision != d.Revision {
				if trace != nil {
					trace.Finish("", fmt.Errorf("snapshot changed"))
				}
				http.Error(w, "采样已变化，请刷新后重试", 409)
				return
			}
			if action == "review" {
				d.Plan = current.Plan
			}
			if err = save(dir, &d, log); err != nil {
				if trace != nil {
					trace.Finish("", err)
				}
				http.Error(w, "记录保存失败", 500)
				return
			}
			if action == "review" {
				d.Plan = in.Plan
				trace.Finish(result.summary(), nil)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(response{d, actor, target.enabled(), report, result})
	}
	mux.HandleFunc("GET /api/state", handle)
	mux.HandleFunc("POST /api/{action}", handle)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'")
		if site := r.Header.Get("Sec-Fetch-Site"); r.Method == "POST" && site != "" && site != "same-origin" {
			http.Error(w, "仅允许应用内请求", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
