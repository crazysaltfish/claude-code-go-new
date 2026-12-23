package relay

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"time"
)

type audit struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
}
type state struct {
	Revision int      `json:"revision"`
	Snapshot Snapshot `json:"snapshot"`
	Plan     Plan     `json:"plan"`
	Log      []audit  `json:"log"`
}

func identity() (string, string, error) {
	u, err := user.Current()
	if err != nil || u.Username == "" || u.Uid == "" {
		return "", "", errors.New("无法识别宿主账号")
	}
	return u.Username, "relay-" + u.Uid + ".json", nil
}
func load(dir string) (state, error) {
	var d state
	_, name, err := identity()
	if err != nil {
		return d, err
	}
	f, err := os.Open(filepath.Join(dir, name))
	if os.IsNotExist(err) {
		return state{Snapshot: demo(false), Plan: Plan{2, 500, 10}}, nil
	}
	if err != nil {
		return d, err
	}
	defer f.Close()
	if err = json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&d); err != nil {
		return d, err
	}
	return d, d.Snapshot.Validate(d.Plan)
}
func save(dir string, d *state, action string) error {
	actor, name, err := identity()
	if err != nil {
		return err
	}
	d.Revision++
	d.Log = append([]audit{{time.Now().UTC(), actor, action}}, d.Log...)
	d.Log = d.Log[:min(24, len(d.Log))]
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".relay-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(d)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

// Latest is the read-only Agent tool surface. It accepts no paths, commands or
// cluster parameters from the model and never returns identifiers or audit data.
func Latest(dir string, overrides Plan) (map[string]any, error) {
	d, err := load(dir)
	if err != nil {
		return nil, errors.New("无法读取 Relay 快照")
	}
	if overrides.Workers != 0 {
		d.Plan.Workers = overrides.Workers
	}
	if overrides.Minutes != 0 {
		d.Plan.Minutes = overrides.Minutes
	}
	if overrides.Capacity != 0 {
		d.Plan.Capacity = overrides.Capacity
	}
	report, err := d.Snapshot.Analyze(d.Plan)
	if err != nil {
		return nil, err
	}
	report.Current.Curve = nil
	return map[string]any{"source": d.Snapshot.Source, "captured": d.Snapshot.Captured, "revision": d.Revision, "partitions": len(d.Snapshot.Parts), "observed": d.Snapshot.Observed, "report": report}, nil
}
