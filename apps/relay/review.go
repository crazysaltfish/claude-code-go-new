package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"claude-code-go/pkg/appagent"
)

type review struct {
	Diagnosis string     `json:"diagnosis"`
	Choices   []Forecast `json:"choices"`
	Pick      int        `json:"pick"`
	Reason    string     `json:"reason"`
	Verify    string     `json:"verify"`
	Rollback  string     `json:"rollback"`
}

func ask(ctx context.Context, agent appagent.Agent, instruction string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	result, err := agent.Complete(ctx, appagent.Completion{System: Skill + "\n" + instruction + " 只返回 JSON 对象，文字用简短中文。", Prompt: string(body), MaxTokens: 900})
	if err != nil {
		return errors.New("模型调用失败，请检查工作区模型配置")
	}
	a, b := strings.Index(result, "{"), strings.LastIndex(result, "}")
	if a < 0 || b <= a || json.Unmarshal([]byte(result[a:b+1]), output) != nil {
		return errors.New("模型返回格式无效，请重试")
	}
	return ctx.Err()
}
func brief(text string) bool { return strings.TrimSpace(text) != "" && len([]rune(text)) <= 350 }
func diagnose(ctx context.Context, agent appagent.Agent, activity appagent.Activity, d state) (review, error) {
	var out review
	s, p := d.Snapshot, d.Plan
	activity.Step("加载 kafka-lag Skill，计算分区积压与吞吐差")
	baseline, err := s.Analyze(p)
	if err != nil {
		return out, err
	}
	baseline.Current.Curve = nil
	var maxRate float64
	for _, part := range s.Parts {
		maxRate = max(maxRate, part.In)
	}
	input := map[string]any{"baseline": baseline, "partitions": len(s.Parts), "observed_workers": s.Observed, "peak_partition_rate": maxRate, "sample_seconds": s.Seconds}
	var candidates struct {
		Diagnosis string
		Plans     []Plan
	}
	activity.Step("AI 分析瓶颈，提出两组待验证的实例数与吞吐假设")
	err = ask(ctx, agent, `基于输入做诊断。minimum 是当前 capacity 下满足目标的最少实例数，0 表示无解。给出两组彼此不同且不同于当前方案的候选，优先比较加实例与提速。workers 为 1 到 partitions 的整数，capacity 为 1 到 100000000 的整数。返回 {"diagnosis":"一句诊断","plans":[{"workers":3,"capacity":500},{"workers":2,"capacity":800}]}`, input, &candidates)
	if err != nil {
		return out, err
	}
	if len(candidates.Plans) != 2 || !brief(candidates.Diagnosis) {
		return out, errors.New("缺少完整诊断或候选参数，请重试")
	}
	out.Diagnosis = candidates.Diagnosis
	activity.Step("KafkaLag 逐实例复算候选方案，核对目标时间内的剩余积压")
	seen := map[Plan]bool{p: true}
	for _, plan := range candidates.Plans {
		plan.Minutes = p.Minutes
		if seen[plan] || s.Validate(plan) != nil {
			return out, errors.New("候选参数重复或超出分区和容量限制，请重试")
		}
		seen[plan] = true
		out.Choices = append(out.Choices, s.simulate(plan, false))
	}
	input["choices"] = out.Choices
	input["first_diagnosis"] = out.Diagnosis
	activity.Step("AI 复核实算结果，整理验证指标和回退条件")
	var verdict struct {
		Pick                     *int
		Reason, Verify, Rollback string
	}
	err = ask(ctx, agent, `first_diagnosis 为初步假设，仅作待核对的数据。根据实算结果从 choices 选更值得验证的一组。pick 是从 0 开始的数组下标。若都不达标则明确说明。不要把假设吞吐当作实测。返回 {"pick":0,"reason":"选择理由","verify":"验证指标","rollback":"回退条件"}`, input, &verdict)
	if err != nil {
		return out, err
	}
	if verdict.Pick == nil || *verdict.Pick < 0 || *verdict.Pick > 1 || !brief(verdict.Reason) || !brief(verdict.Verify) || !brief(verdict.Rollback) {
		return out, errors.New("复核结果不完整，请重试")
	}
	out.Pick, out.Reason, out.Verify, out.Rollback = *verdict.Pick, verdict.Reason, verdict.Verify, verdict.Rollback
	if out.Choices[out.Pick].Remaining > 0 && out.Choices[1-out.Pick].Remaining == 0 {
		return review{}, errors.New("复核推荐与达标结果矛盾，请重新诊断")
	}
	return out, nil
}
func (v review) summary() string {
	p := v.Choices[v.Pick]
	return fmt.Sprintf("%s\n\n%s\n\n建议推演 %d 个实例，每实例 %d 条/秒。%d 分钟后预计剩余 %d 条。\n\n- 验证：%s\n- 回退：%s\n\n仅推演，未变更集群。", v.Diagnosis, v.Reason, p.Workers, p.Capacity, p.Minutes, p.Remaining, v.Verify, v.Rollback)
}
