package studio

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

var colorCode = regexp.MustCompile("^#[a-fA-F0-9]{6}$")
var beatLine = regexp.MustCompile("^[01]{16}$")

func short(s string, n int) bool {
	return strings.TrimSpace(s) != "" && len(utf16.Encode([]rune(s))) <= n
}

func uniqueNames(names []string) bool {
	seen := map[string]bool{}
	for _, n := range names {
		if !short(n, 16) || seen[strings.TrimSpace(n)] {
			return false
		}
		seen[strings.TrimSpace(n)] = true
	}
	return true
}

func hasFields(data json.RawMessage, names ...string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) != len(names) {
		return false
	}
	for _, n := range names {
		if fields[n] == nil || string(fields[n]) == "null" {
			return false
		}
	}
	return true
}

// Match the editor’s preview constraints before announcing success in chat.
func (e Editor) summary(data json.RawMessage) (string, bool) {
	var result string
	switch e.ID {
	case "ink":
		var d struct {
			Title, Subtitle, Date, Art string
			Colors                     []string
			Seed, Density              int
		}
		if !hasFields(data, "title", "subtitle", "date", "art", "colors", "seed", "density") ||
			json.Unmarshal(data, &d) != nil || !short(d.Title, 28) ||
			len(utf16.Encode([]rune(d.Subtitle))) > 60 || len(utf16.Encode([]rune(d.Date))) > 32 ||
			d.Seed < 1 || d.Seed > 999 || d.Density < 3 || d.Density > 24 || len(d.Colors) != 4 {
			return "", false
		}
		for _, c := range d.Colors {
			if !colorCode.MatchString(c) {
				return "", false
			}
		}
		art := map[string]string{"peaks": "远山", "orbit": "星轨", "wave": "声场"}[d.Art]
		if art == "" {
			return "", false
		}
		result = fmt.Sprintf("《%s》 · %s · %d 层", d.Title, art, d.Density)
	case "pulse":
		var d struct {
			Name       string
			BPM, Swing int
			Tracks     []string
		}
		if !hasFields(data, "name", "bpm", "swing", "tracks") ||
			json.Unmarshal(data, &d) != nil || !short(d.Name, 32) ||
			d.BPM < 60 || d.BPM > 180 || d.Swing < 0 || d.Swing > 60 || len(d.Tracks) != 6 {
			return "", false
		}
		for _, track := range d.Tracks {
			if !beatLine.MatchString(track) {
				return "", false
			}
		}
		result = fmt.Sprintf("《%s》 · %d BPM · 摇摆 %d%%", d.Name, d.BPM, d.Swing)
	case "prism":
		var d struct {
			Title    string
			Options  []string
			Criteria []json.RawMessage
		}
		if !hasFields(data, "title", "options", "criteria") ||
			json.Unmarshal(data, &d) != nil || !short(d.Title, 48) ||
			len(d.Options) < 2 || len(d.Options) > 5 || !uniqueNames(d.Options) ||
			len(d.Criteria) < 2 || len(d.Criteria) > 7 {
			return "", false
		}
		var labels []string
		for _, row := range d.Criteria {
			var c struct {
				Label  string
				Weight int
				Scores []int
			}
			if !hasFields(row, "label", "weight", "scores") || json.Unmarshal(row, &c) != nil ||
				c.Weight < 1 || c.Weight > 10 || len(c.Scores) != len(d.Options) {
				return "", false
			}
			for _, score := range c.Scores {
				if score < 1 || score > 10 {
					return "", false
				}
			}
			labels = append(labels, c.Label)
		}
		if !uniqueNames(labels) {
			return "", false
		}
		result = fmt.Sprintf("%s · %d 个方案，%d 项指标", d.Title, len(d.Options), len(d.Criteria))
	default:
		return "", false
	}
	return result + "\n\n已将建议返回应用，预览确认后才会修改作品。", true
}
