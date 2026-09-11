package search

import (
	"strings"
	"testing"
)

func TestNormalizeExpandsPhotographySynonyms(t *testing.T) {
	got := Normalize("  夕阳　雪山 ")
	for _, want := range []string{"夕阳", "日落", "晚霞", "雪山", "雪峰"} {
		if !containsTerm(got, want) {
			t.Fatalf("Normalize() = %q, missing %q", got, want)
		}
	}
}

func TestNormalizeLeavesEmptyQueryEmpty(t *testing.T) {
	if got := Normalize("  "); got != "" {
		t.Fatalf("Normalize(empty) = %q", got)
	}
}

func TestPlanGroupsCompactChineseQueryByConcept(t *testing.T) {
	plan := Plan("蓝色夜景")
	if len(plan.Groups) != 2 {
		t.Fatalf("groups = %#v, want color and night groups", plan.Groups)
	}
}

func TestShouldPreferSemanticForDescriptiveQueries(t *testing.T) {
	if ShouldPreferSemantic("沙漠") {
		t.Fatal("short direct keyword should stay lexical-first")
	}
	if !ShouldPreferSemantic("有倒影的蓝绿色高山湖泊") || !ShouldPreferSemantic("城市夜晚的孤独感") {
		t.Fatal("descriptive searches should prefer semantic retrieval")
	}
}

func containsTerm(value, term string) bool {
	for _, item := range split(value) {
		if item == term {
			return true
		}
	}
	return false
}

func split(value string) []string {
	return strings.Fields(value)
}
