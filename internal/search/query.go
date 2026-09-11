// Package search contains query normalization shared by public search and indexing.
package search

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var synonymGroups = [][]string{
	{"夕阳", "日落", "晚霞", "落日"},
	{"雪山", "雪峰", "高山", "山峰"},
	{"人像", "肖像", "人物摄影", "人物"},
	{"街拍", "街头摄影", "街头"},
	{"夜景", "夜晚", "夜间"},
	{"海边", "海岸", "海滩"},
	{"森林", "树林", "林地"},
	{"荒漠", "沙漠", "沙丘"},
	{"黑白", "单色", "黑白摄影"},
	{"蓝色", "蓝调", "冷色", "蓝色调", "冷调"},
	{"暖色", "橙色调", "暖调"},
	{"瀑布", "waterfall"},
	{"湖泊", "湖", "高山湖泊", "lake"},
	{"倒影", "水面倒影", "反射", "reflection"},
	{"行旅", "旅途", "徒步", "hiking"},
	{"孤独", "孤寂", "寂静"},
}

var synonymLookup = buildSynonymLookup()

type QueryPlan struct {
	Original string
	Terms    []string
	Groups   [][]string
}

func Plan(value string) QueryPlan {
	original := strings.TrimSpace(strings.ToLower(strings.Map(normalizeRune, value)))
	if original == "" {
		return QueryPlan{}
	}
	seen := make(map[string]struct{})
	terms := make([]string, 0, 8)
	groups := make([][]string, 0, 8)
	termsToPlan := strings.Fields(original)
	if len(termsToPlan) == 1 {
		// Chinese users usually do not type spaces. Recover known photography
		// concepts from a compact phrase such as “蓝色夜景”.
		termsToPlan = nil
		for _, group := range synonymGroups {
			for _, term := range group {
				if strings.Contains(original, term) {
					termsToPlan = append(termsToPlan, term)
					break
				}
			}
		}
		if len(termsToPlan) == 0 {
			termsToPlan = []string{original}
		}
	}
	for _, term := range termsToPlan {
		group := []string{term}
		group = append(group, synonymLookup[term]...)
		groups = append(groups, group)
		for _, candidate := range group {
			if _, ok := seen[candidate]; ok {
				continue
			}
			seen[candidate] = struct{}{}
			terms = append(terms, candidate)
		}
	}
	return QueryPlan{Original: original, Terms: terms, Groups: groups}
}

// Normalize returns a stable query that preserves the user's terms and adds
// only small, domain-specific synonym expansions. It never calls an AI model.
func Normalize(value string) string {
	return strings.Join(Plan(value).Terms, " ")
}

// ShouldPreferSemantic identifies descriptive searches where preserving the
// relationship between several words matters more than matching one broad
// label. Short, direct requests such as “沙漠” remain keyword-first.
func ShouldPreferSemantic(value string) bool {
	original := strings.TrimSpace(strings.ToLower(strings.Map(normalizeRune, value)))
	if original == "" {
		return false
	}
	if len(strings.Fields(original)) >= 3 {
		return true
	}
	return utf8.RuneCountInString(strings.ReplaceAll(original, " ", "")) >= 7
}

func normalizeRune(value rune) rune {
	if value == '\u3000' {
		return ' '
	}
	if unicode.IsSpace(value) {
		return ' '
	}
	return value
}

func buildSynonymLookup() map[string][]string {
	lookup := make(map[string][]string)
	for _, group := range synonymGroups {
		for _, term := range group {
			for _, synonym := range group {
				if synonym != term {
					lookup[term] = append(lookup[term], synonym)
				}
			}
		}
	}
	return lookup
}
