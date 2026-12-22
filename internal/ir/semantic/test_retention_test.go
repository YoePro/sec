package semantic

import "testing"

// Removing unreached functions removes their call ABI records too: the
// remaining records keep their functions and calls, numbered from one.
// Rules: rules/tooling/testing.md — § 28.7; package25 §§ 35, 38.
func TestRetainReachableKeepsCallABIsConsistent(t *testing.T) {
	module := callABIModule(t, "amd64")
	records := map[FunctionID]CallABIRecord{}
	for _, record := range module.CallABIs {
		records[record.Function] = record
	}
	RetainReachable([]*Module{module}, func(function *Function) bool { return function.ID == "main::grow(main::Big)" })
	if len(module.Functions) != 2 || len(module.CallABIs) != 2 {
		t.Fatalf("kept %d functions and %d records, want grow and note", len(module.Functions), len(module.CallABIs))
	}
	if err := verifyCallABIs(module); err != nil {
		t.Fatal(err)
	}
	for _, function := range module.Functions {
		record, ok := module.CallABIOf(function.CallABI)
		if !ok || record.Function != function.ID || len(record.Operands) != len(records[function.ID].Operands) {
			t.Fatalf("%s names %+v", function.ID, record)
		}
	}
}
