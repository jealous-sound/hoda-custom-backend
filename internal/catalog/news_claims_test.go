package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func newsClaimsTable(t *testing.T, edit func(claims []any) []any) func(name string) ([]byte, error) {
	t.Helper()
	shipped, err := embedded.ReadFile("data/" + NewsClaimsFile)
	if err != nil {
		t.Fatal(err)
	}
	var table map[string]any
	if err := json.Unmarshal(shipped, &table); err != nil {
		t.Fatal(err)
	}
	table["claims"] = edit(table["claims"].([]any))
	edited, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	return func(string) ([]byte, error) { return edited, nil }
}

func TestABrokenNewsClaimIsRejected(t *testing.T) {
	first := func(field string, value any) func(claims []any) []any {
		return func(claims []any) []any {
			claims[0].(map[string]any)[field] = value
			return claims
		}
	}
	prize := func(kind, id string, count, index int) map[string]any {
		return map[string]any{"prizes": []any{map[string]any{"kind": kind, "id": id, "count": count, "index": index}}}
	}
	broken := []struct {
		name, refusedFor string
		edit             func(claims []any) []any
	}{
		{"no id", "distinct id", first("id", "")},
		{"same id twice", "distinct id", func(claims []any) []any { return append(claims, claims[0]) }},
		{"empty window", "ends before", first("ends_at", 1)},
		{"nothing to give", "gives 0 things", first("reward", map[string]any{})},
		{"two things in one row", "gives 2 things", first("reward", map[string]any{"gems": 1, "gold": 1})},
		{"negative gems", "takes instead", first("reward", map[string]any{"gems": -1})},
		{"unknown hero", "unknown hero", first("reward", prize(PrizeUnit, "UNIT_NOBODY", 1, 0))},
		{"no copies", "gives 0 of", first("reward", prize(PrizeUnit, "UNIT_WINTERSENDCULLEN", 0, 0))},
		{"another pack's voucher", "not at index", first("reward", prize(PrizeVoucher, "wintersend", 1, 0))},
	}
	c := mustDefault(t)
	for _, test := range broken {
		copied := *c
		err := copied.loadNewsClaims(newsClaimsTable(t, test.edit))
		if err == nil || !strings.Contains(err.Error(), test.refusedFor) {
			t.Errorf("%s gave %v, want %q", test.name, err, test.refusedFor)
		}
	}
}
