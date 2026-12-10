package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

const floatContractConstantTests = `module bounds

type Offset float64 range -100..50
type Unit float64 range 0..<1

test "constrained extrema" {
    testing.Expect(float64(Offset.Min) == -100.0)
    testing.Expect(float64(Offset.Max) == 50.0)
    testing.Expect(float64(Offset.Epsilon) == float64.Epsilon)
    testing.Expect(float64(Unit.Max) < 1.0)
    testing.Expect(float64(Unit.Max) > 0.9999999)
}
`

// MD-150 § 7: the contract-derived Min/Max of a constrained float reach
// native execution as the admitted extrema (an exclusive maximum strictly
// below its bound), and an admitted Epsilon keeps the carrier value.
// Rules: rules/library/core-library.md — § 9.4(6).
func TestContractDerivedFloatConstantsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"bounds_test.sec": floatContractConstantTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != 0 {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	if !strings.Contains(out.String(), `PASS          bounds "constrained extrema"`) {
		t.Fatalf("missing pass in\n%s", out.String())
	}
}
