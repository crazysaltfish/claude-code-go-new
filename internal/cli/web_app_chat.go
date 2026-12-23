package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"claude-code-go/internal/sessions"
	"claude-code-go/internal/types"
	"claude-code-go/pkg/appagent"
)

func (a *webAppAgent) ForApp(id, name string) appagent.Agent {
	scoped := *a
	scoped.id, scoped.name = id, name
	return &scoped
}

type appTurnKey struct{}

type appTurn struct {
	mu       sync.Mutex
	chat     *webChat
	user     types.Message
	ctx      context.Context
	cancel   context.CancelFunc
	start    time.Time
	steps    []string
	finished bool
}

func appText(role, value string) types.Message {
	content, _ := json.Marshal([]map[string]string{{"type": "text", "text": value}})
	return types.Message{Role: role, Content: content}
}

// Begin allocates a regular resumable chat but does not submit a second model
// request. The App owns execution until Finish releases the composer.
func (a *webAppAgent) Begin(parent context.Context, view, prompt string) (context.Context, appagent.Activity) {
	ctx, cancel := context.WithCancel(parent)
	t := &appTurn{ctx: ctx, cancel: cancel, start: time.Now(), user: appText("user", prompt)}
	ctx = context.WithValue(ctx, appTurnKey{}, t)
	s := a.server
	config := s.root.webConfig()
	config.Resume, config.Continue = "", false
	app := NewApp(&config, s.root.version)
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := func() {
		app.cancel()
		s.starts.emit("app_chat_error", map[string]string{"app": a.id, "view": limitRunes(view, 80)})
	}
	if err := app.Initialize(); err != nil {
		failed()
		return ctx, t
	}
	app.session.History = []types.Message{t.user}
	app.session.Title = a.name + " · " + sessions.Title(app.session.History)
	chat, err := s.add(app)
	if err != nil {
		failed()
		return ctx, t
	}
	t.chat = chat
	chat.mu.Lock()
	chat.busy = true
	chat.cancel = cancel
	chat.emitLocked("busy", true)
	chat.mu.Unlock()
	s.starts.emit("app_chat", map[string]string{"id": chat.id, "app": a.id, "view": limitRunes(view, 80)})
	return ctx, t
}

func (t *appTurn) Step(label string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished || t.chat == nil {
		return
	}
	t.steps = append(t.steps, fmt.Sprintf("%.1fs　%s", time.Since(t.start).Seconds(), label))
	t.chat.emit("app_step", map[string]any{"label": label, "start": t.start.UnixMilli(), "elapsed": time.Since(t.start).Milliseconds()})
}

func (t *appTurn) Finish(summary string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return
	}
	t.finished = true
	defer t.cancel()
	c := t.chat
	if c == nil {
		return
	}
	status := "已完成"
	switch {
	case errors.Is(t.ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		status, summary = "已超时", "请稍后重试。"
	case t.ctx.Err() != nil || errors.Is(err, context.Canceled):
		status, summary = "已停止", "本次协作已取消。"
	case err != nil:
		status, summary = "执行失败", "请检查应用中的错误提示或工作区模型配置后重试。"
	}
	answer := fmt.Sprintf("**%s · %.1f 秒**\n\n%s", status, time.Since(t.start).Seconds(), summary)
	transcript := answer
	if len(t.steps) > 0 {
		transcript = "- " + strings.Join(t.steps, "\n- ") + "\n\n" + answer
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.app.queryEngine.RecordAppTurn(t.user, appText("assistant", transcript)); err != nil {
		c.emitLocked("error", "协作记录保存失败")
	}
	c.emitLocked("app_result", answer)
	c.cancel = nil
	c.busy = false
	c.emitLocked("busy", false)
}

// Older App builds using the private bridge have no explicit activity scope.
// An individual capability call still receives its own execution record.
func (a *webAppAgent) Complete(ctx context.Context, in appagent.Completion) (string, error) {
	if _, ok := ctx.Value(appTurnKey{}).(*appTurn); ok {
		return a.complete(ctx, in)
	}
	ctx, t := a.Begin(ctx, "", "调用工作区模型")
	t.Step("正在生成应用内容")
	text, err := a.complete(ctx, in)
	t.Finish("模型结果已返回应用。", err)
	return text, err
}
func (a *webAppAgent) Search(ctx context.Context, in appagent.Search) (appagent.Results, error) {
	if _, ok := ctx.Value(appTurnKey{}).(*appTurn); ok {
		return a.searchPublic(ctx, in)
	}
	ctx, t := a.Begin(ctx, "", "检索公开资料")
	t.Step("正在检索 " + limitRunes(in.Query, 120))
	results, err := a.searchPublic(ctx, in)
	t.Finish(fmt.Sprintf("已向应用返回 %d 条资料。", len(results.Sources)), err)
	return results, err
}
