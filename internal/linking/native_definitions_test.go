package linking

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// TestDuplicateNativeDefinitions retains all canonical conflicts/providers and
// keeps declaration identity distinct from artifact and encoded symbol names.
// Rules: rules/compiler/linking.md — §§8,15,19,23,64.
func TestDuplicateNativeDefinitions(t *testing.T) {
	a, b, c := archiveTestSymbol(t, "a").Native, archiveTestSymbol(t, "b").Native, archiveTestSymbol(t, "c").Native
	input := []NativeDefinition{
		{Symbol: a, Unit: "third", Archive: "archive-z"},
		{Symbol: b, Unit: "second", Archive: "archive-a"},
		{Symbol: a, Unit: "first"},
		{Symbol: c, Unit: "third", Archive: "archive-z"},
		{Symbol: b, Unit: "first"},
		{Symbol: a, Unit: "second", Archive: "archive-a"},
	}
	err := ValidateNativeDefinitions(input)
	var conflict *NativeDefinitionConflictError
	if !errors.As(fmt.Errorf("resolved link inputs: %w", err), &conflict) || len(conflict.Conflicts) != 2 {
		t.Fatal(err)
	}
	for _, item := range conflict.Conflicts {
		want := []LinkUnitIdentity{"first", "second"}
		if item.Symbol == a {
			want = append(want, "third")
		}
		for i, provider := range item.Providers {
			if provider.Symbol != item.Symbol || provider.Unit != want[i] {
				t.Fatal(item)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("unit %q", provider.Unit)) {
				t.Fatal("provider omitted from diagnostic", err)
			}
			if provider.Archive != "" && !strings.Contains(err.Error(), fmt.Sprintf("archive %q", provider.Archive)) {
				t.Fatal("archive provenance lost", err)
			}
		}
		if len(item.Providers) != len(want) || !strings.Contains(err.Error(), item.Symbol.String()) {
			t.Fatal(item, err)
		}
	}
	baseline := err.Error()
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 100; i++ {
		rng.Shuffle(len(input), func(i, j int) { input[i], input[j] = input[j], input[i] })
		actual := ValidateNativeDefinitions(input)
		if actual.Error() != baseline {
			t.Fatal("input order changed conflict report", actual)
		}
		var details *NativeDefinitionConflictError
		if !errors.As(actual, &details) || !reflect.DeepEqual(conflict, details) {
			t.Fatal(actual)
		}
	}
	// Concurrent readers cannot sort or change caller-owned records.
	before := append([]NativeDefinition(nil), input...)
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := ValidateNativeDefinitions(input); err == nil || err.Error() != baseline {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if !reflect.DeepEqual(before, input) {
		t.Fatal("validator mutated its input")
	}
	// The structured error and each repeated validation own their provider slices.
	conflict.Conflicts[0].Providers[0].Unit = "mutated"
	if actual := ValidateNativeDefinitions(input); actual.Error() != baseline {
		t.Fatal("aliased error state", actual)
	}
}

// TestNativeDefinitionValidation accepts distinct identities even from the same
// unit and rejects malformed producer data without calling it a source conflict.
// Rules: rules/compiler/linking.md — §§8,15,18,23-24.
func TestNativeDefinitionValidation(t *testing.T) {
	a, b := archiveTestSymbol(t, "a").Native, archiveTestSymbol(t, "b").Native
	if err := ValidateNativeDefinitions(nil); err != nil {
		t.Fatal(err)
	}
	if err := ValidateNativeDefinitions([]NativeDefinition{{Symbol: a, Unit: "unit"}, {Symbol: b, Unit: "unit"}}); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][]NativeDefinition{
		"missing identity":     {{Unit: "unit"}},
		"missing provider":     {{Symbol: a}},
		"repeated row":         {{Symbol: a, Unit: "unit"}, {Symbol: a, Unit: "unit"}},
		"inconsistent archive": {{Symbol: a, Unit: "unit", Archive: "one"}, {Symbol: b, Unit: "unit", Archive: "two"}},
	} {
		t.Run(name, func(t *testing.T) {
			err := ValidateNativeDefinitions(input)
			var conflict *NativeDefinitionConflictError
			if err == nil || errors.As(err, &conflict) {
				t.Fatal(err)
			}
		})
	}
}
