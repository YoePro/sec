package testsupport

import (
	"fmt"
	"reflect"
)

// FactMode states whether the selected semantic projection is closed or open.
// Rules: rules/compiler/compiler_testing.md §§7,21,54.
type FactMode string

const (
	FactsExactly FactMode = "exactly"
	FactsContain FactMode = "contain"
)

// FactExpectation is an independent typed oracle over a caller-selected semantic
// projection. Required is a multiset: repeated facts require repeated occurrences.
// Exactly also excludes additional facts. Forbidden always excludes every match.
// Slice order is incidental; order inside an individual fact remains semantic.
// Rules: rules/compiler/compiler_testing.md §§7,21,54.
type FactExpectation[T any] struct {
	Mode      FactMode
	Required  []T
	Forbidden []T
}

// CheckFacts compares actual structured facts without printing/parsing IR or
// deriving expectations from the observed module. It rejects contradictory or
// vacuous open expectations and reports stable indices instead of unstable map
// dumps. Callers must select all relevant fields and verify IR independently;
// ignored fields are not evidence of semantic preservation.
// Rules: rules/compiler/compiler_testing.md §§7,20–21,53–54.
func CheckFacts[T any](actual []T, want FactExpectation[T]) error {
	if want.Mode != FactsExactly && want.Mode != FactsContain {
		return fmt.Errorf("unknown fact assertion mode %q", want.Mode)
	}
	if want.Mode == FactsContain && len(want.Required)+len(want.Forbidden) == 0 {
		return fmt.Errorf("empty open fact assertion")
	}
	for required, fact := range want.Required {
		for forbidden, excluded := range want.Forbidden {
			if reflect.DeepEqual(fact, excluded) {
				return fmt.Errorf("required fact %d contradicts forbidden fact %d", required, forbidden)
			}
		}
	}
	for forbidden, excluded := range want.Forbidden {
		for index, fact := range actual {
			if reflect.DeepEqual(fact, excluded) {
				return fmt.Errorf("forbidden fact %d present at actual index %d", forbidden, index)
			}
		}
	}
	used := make([]bool, len(actual))
	for required, fact := range want.Required {
		found := false
		for index, candidate := range actual {
			if !used[index] && reflect.DeepEqual(fact, candidate) {
				used[index] = true
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("required fact %d missing (including multiplicity)", required)
		}
	}
	if want.Mode == FactsExactly && len(actual) != len(want.Required) {
		return fmt.Errorf("exact fact count: got %d, want %d", len(actual), len(want.Required))
	}
	return nil
}
