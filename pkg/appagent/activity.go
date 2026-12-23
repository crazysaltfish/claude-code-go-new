package appagent

import (
	"context"
	"net/http"
)

// Activity is the user-facing record of one App action. It never receives
// system instructions, raw model inputs or private tool data.
type Activity interface {
	Step(string)
	Finish(string, error)
}

type Observer interface {
	Begin(context.Context, string, string) (context.Context, Activity)
}

type silent struct{}

func (silent) Step(string)          {}
func (silent) Finish(string, error) {}

// Begin is optional so standalone Apps and scripted Agents still work.
func Begin(r *http.Request, agent Agent, prompt string) (context.Context, Activity) {
	ctx := r.Context()
	if observer, ok := agent.(Observer); ok {
		return observer.Begin(ctx, r.Header.Get("X-App-View"), prompt)
	}
	if client, ok := agent.(*Client); ok && r.Header.Get(tokenHeader) != "" {
		remote := remoteActivity{client, context.WithValue(ctx, tokenKey{}, r.Header.Get(tokenHeader))}
		if remote.send(update{Kind: "begin", Text: prompt, View: r.Header.Get("X-App-View")}) == nil {
			return remote.ctx, remote
		}
	}
	return ctx, silent{}
}
