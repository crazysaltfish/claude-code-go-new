package appagent

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"sync"
)

// Bridge associates calls over the private socket with the lifetime of the
// browser request that launched them. Tokens only work on this App's socket.
type Bridge struct {
	agent   Agent
	pending sync.Map
}

func NewBridge(agent Agent) *Bridge { return &Bridge{agent: agent} }

type operation struct {
	mu       sync.Mutex
	ctx      context.Context
	activity Activity
	done     bool
	steps    int
}

const tokenHeader = "X-Claude-App-Operation"

type tokenKey struct{}

func (b *Bridge) Wrap(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := rand.Text()
		r.Header.Set(tokenHeader, token)
		op := &operation{ctx: r.Context()}
		b.pending.Store(token, op)
		defer func() {
			b.pending.Delete(token)
			op.mu.Lock()
			defer op.mu.Unlock()
			op.done = true
			if op.activity != nil {
				op.activity.Finish("", context.Canceled)
			}
		}()
		proxy.ServeHTTP(w, r)
	})
}

type update struct {
	Kind, Text, View string
	Failed, Stopped  bool
}

func (b *Bridge) Handler() http.Handler {
	handler := Handler(b.agent)
	observer, ok := b.agent.(Observer)
	if !ok {
		return handler
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get(tokenHeader)
		if token == "" {
			handler.ServeHTTP(w, r)
			return
		}
		value, ok := b.pending.Load(token)
		if !ok {
			send(w, 409, reply{Error: "App request ended"})
			return
		}
		op := value.(*operation)
		if r.Method == "POST" && r.URL.Path == "/v1/activity" {
			var u update
			if !decode(w, r, &u) {
				return
			}
			op.mu.Lock()
			defer op.mu.Unlock()
			if !op.apply(observer, u) {
				send(w, 400, reply{Error: "invalid activity update"})
				return
			}
			send(w, 200, reply{})
			return
		}
		op.mu.Lock()
		ctx, active := op.ctx, !op.done && op.activity != nil
		op.mu.Unlock()
		if !active || ctx.Err() != nil {
			send(w, 409, reply{Error: "App activity stopped"})
			return
		}
		call, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(r.Context(), cancel)
		defer stop()
		defer cancel()
		handler.ServeHTTP(w, r.WithContext(call))
	})
}

func (op *operation) apply(observer Observer, u update) bool {
	if op.done || len(u.Text) > 8192 {
		return false
	}
	if u.Kind == "begin" && op.activity == nil {
		op.ctx, op.activity = observer.Begin(op.ctx, u.View, u.Text)
		return true
	}
	if op.activity == nil {
		return false
	}
	switch u.Kind {
	case "step":
		if op.steps >= 64 {
			return false
		}
		op.steps++
		op.activity.Step(u.Text)
	case "finish":
		var err error
		if u.Stopped {
			err = context.Canceled
		} else if u.Failed {
			err = errors.New("App failed")
		}
		op.activity.Finish(u.Text, err)
		op.activity = nil
		op.done = true
	default:
		return false
	}
	return true
}

type remoteActivity struct {
	client *Client
	ctx    context.Context
}

func (a remoteActivity) send(u update) error {
	return a.client.post(a.ctx, "/v1/activity", u, &reply{})
}
func (a remoteActivity) Step(text string) { _ = a.send(update{Kind: "step", Text: text}) }
func (a remoteActivity) Finish(text string, err error) {
	_ = a.send(update{Kind: "finish", Text: text, Failed: err != nil, Stopped: errors.Is(err, context.Canceled)})
}
