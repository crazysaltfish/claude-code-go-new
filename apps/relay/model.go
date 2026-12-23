// Package relay models Kafka consumer lag from two read-only offset samples.
package relay

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

//go:embed SKILL.md
var Skill string

type Partition struct {
	ID  int     `json:"id"`
	Lag int64   `json:"lag"`
	In  float64 `json:"in"`
	Out float64 `json:"out"`
}
type Plan struct {
	Workers  int `json:"workers"`
	Capacity int `json:"capacity"`
	Minutes  int `json:"minutes"`
}
type Snapshot struct {
	Captured string      `json:"captured,omitempty"`
	Source   string      `json:"source"`
	Parts    []Partition `json:"parts"`
	Observed int         `json:"observed"`
	Seconds  float64     `json:"seconds"`
}
type Forecast struct {
	Plan
	ETA        int64   `json:"eta_seconds"`
	Remaining  int64   `json:"remaining"`
	Curve      []int64 `json:"curve,omitempty"`
	Bottleneck int     `json:"bottleneck"`
	Peak       float64 `json:"peak_rate"`
}
type Report struct {
	Lag     int64     `json:"lag"`
	In      float64   `json:"in"`
	Out     float64   `json:"out"`
	Hot     Partition `json:"hot"`
	Current Forecast  `json:"current"`
	Minimum int       `json:"minimum"`
}

func demo(hot bool) Snapshot {
	s := Snapshot{Source: "示例 · 订单消费", Observed: 2, Seconds: 60}
	for i, rate := range []float64{156, 117, 132, 230, 164, 119, 135, 100} {
		lag := []int64{14500, 7300, 11200, 41000, 16200, 5600, 12700, 9500}[i]
		if hot && i == 3 {
			rate = 710
			lag = 136000
			s.Source = "示例 · 热分区"
		}
		s.Parts = append(s.Parts, Partition{i, lag, rate, 110})
	}
	return s
}

func (s Snapshot) Validate(p Plan) error {
	if len(s.Parts) < 1 || len(s.Parts) > 512 ||
		p.Workers < 1 || p.Workers > len(s.Parts) ||
		p.Capacity < 1 || p.Capacity > 100000000 || p.Minutes < 1 || p.Minutes > 1440 {
		return errors.New("实例数应在分区数以内，吞吐为 1–100000000，目标为 1–1440 分钟")
	}
	return nil
}

// Simulate groups backlog by worker. Idle workers cannot drain other workers'
// partitions. A worker exactly at capacity can only keep up with new traffic.
func (s Snapshot) simulate(p Plan, curve bool) Forecast {
	type load struct{ lag, rate float64 }
	loads := make([]load, p.Workers)
	for i, part := range s.Parts {
		l := &loads[i%p.Workers]
		l.lag += float64(part.Lag)
		l.rate += part.In
	}
	f := Forecast{Plan: p}
	var worst float64
	for i, l := range loads {
		spare := float64(p.Capacity) - l.rate
		eta := 0.0
		if spare < 0 || spare == 0 && l.lag > 0 {
			eta = math.Inf(1)
		} else if spare > 0 {
			eta = l.lag / spare
		}
		if eta > worst || eta == worst && l.rate > f.Peak {
			worst = eta
			f.Bottleneck = i
			f.Peak = l.rate
		}
	}
	if worst >= math.MaxInt64 {
		f.ETA = -1
	} else {
		f.ETA = int64(math.Ceil(worst))
	}
	remaining := func(seconds int) int64 {
		var n float64
		for _, l := range loads {
			n += math.Max(0, l.lag+(l.rate-float64(p.Capacity))*float64(seconds))
		}
		return int64(math.Ceil(n))
	}
	f.Remaining = remaining(p.Minutes * 60)
	if curve {
		for i := 0; i <= 30; i++ {
			f.Curve = append(f.Curve, remaining(i*p.Minutes*2))
		}
	}
	return f
}
func (s Snapshot) Analyze(p Plan) (Report, error) {
	if err := s.Validate(p); err != nil {
		return Report{}, err
	}
	r := Report{Hot: s.Parts[0], Current: s.simulate(p, true)}
	for _, part := range s.Parts {
		r.Lag += part.Lag
		r.In += part.In
		r.Out += part.Out
		if part.Lag > r.Hot.Lag {
			r.Hot = part
		}
	}
	for n := 1; n <= len(s.Parts); n++ {
		p.Workers = n
		if f := s.simulate(p, false); f.ETA >= 0 && f.ETA <= int64(p.Minutes*60) {
			r.Minimum = n
			break
		}
	}
	return r, nil
}

type offset struct {
	committed, end int64
	consumer       string
}
type sample struct {
	group, topic string
	offsets      map[int]offset
}

func parse(raw, filter string) (sample, error) {
	s := sample{offsets: make(map[int]offset)}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(line, "Warning:") || len(fields) > 2 && fields[2] == "PARTITION" {
			continue
		}
		if len(fields) < 6 {
			return s, errors.New("需要 Kafka --describe 的 GROUP TOPIC PARTITION CURRENT-OFFSET LOG-END-OFFSET LAG 六列")
		}
		if filter != "" && fields[1] != filter {
			continue
		}
		if len(s.offsets) > 0 && (s.group != fields[0] || s.topic != fields[1]) {
			return s, errors.New("每次请只导入一个消费组下的一个主题")
		}
		s.group, s.topic = fields[0], fields[1]
		id, a := strconv.Atoi(fields[2])
		c, b := strconv.ParseInt(fields[3], 10, 64)
		end, e := strconv.ParseInt(fields[4], 10, 64)
		lag, d := strconv.ParseInt(fields[5], 10, 64)
		if a != nil || b != nil || e != nil || d != nil || id < 0 || id > 1000000 || c < 0 || end < c || lag != end-c || lag > 1e12 {
			return s, errors.New("位点缺失、超限或 LAG 与位点差不符，请重新采样")
		}
		if _, dup := s.offsets[id]; dup || len(s.offsets) >= 512 {
			return s, errors.New("分区重复或超过 512 个分区")
		}
		item := offset{committed: c, end: end}
		if len(fields) > 6 && fields[6] != "-" {
			item.consumer = fields[6]
		}
		s.offsets[id] = item
	}
	if len(s.offsets) == 0 {
		return s, errors.New("没有找到匹配的分区数据")
	}
	return s, nil
}
func compare(a, b sample, seconds float64, source string) (Snapshot, error) {
	s := Snapshot{Source: source, Seconds: seconds}
	if seconds < 1 || seconds > 86400 || a.group != b.group || a.topic != b.topic || len(a.offsets) != len(b.offsets) {
		return s, errors.New("两次采样需同组、同主题、同分区，间隔 1–86400 秒")
	}
	members := map[string]bool{}
	for id, y := range b.offsets {
		x, ok := a.offsets[id]
		if !ok || y.end < x.end || y.committed < x.committed {
			return s, fmt.Errorf("P%d 分区变化或位点回退，请重新采样", id)
		}
		in, out := float64(y.end-x.end)/seconds, float64(y.committed-x.committed)/seconds
		if in > 1e9 || out > 1e9 {
			return s, errors.New("采样速率超限")
		}
		s.Parts = append(s.Parts, Partition{id, y.end - y.committed, in, out})
		if y.consumer != "" {
			members[y.consumer] = true
		}
	}
	s.Observed = len(members)
	sort.Slice(s.Parts, func(i, j int) bool { return s.Parts[i].ID < s.Parts[j].ID })
	return s, nil
}
