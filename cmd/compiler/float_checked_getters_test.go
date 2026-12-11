package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

const floatCheckedGetterTests = `module measure

type Offset float64 range -100..50
type Step float64 in [-2.5, 2.5, -2.0, 2.0]

fn Absolute(value: Offset) Result[Offset, ContractError] {
    let absolute := try value.Abs
    return Ok(absolute)
}

test "abs inside the range" {
    let value: Offset := -40.0
    let absolute := try value.Abs
    testing.Expect(float64(absolute) == 40.0)
}

test "abs violates the range" {
    let value: Offset := -80.0
    let absolute := try value.Abs
    discard absolute
}

test "abs failure is an ordinary result" {
    let value: Offset := -80.0
    match Absolute(value) {
        Ok(absolute) => {
            testing.Expect(float64(absolute) != 80.0 && false)
        }
        Err(_) => {}
    }
}

test "floor stays a member" {
    let value: Step := 2.5
    let lower := try value.Floor
    testing.Expect(float64(lower) == 2.0)
}

test "floor leaves the members" {
    let value: Step := -2.5
    let lower := try value.Floor
    discard lower
}

test "floor of a closed range stays plain" {
    let value: Offset := -99.5
    testing.Expect(float64(value.Floor) == -100.0)
}
`

// MD-150 § 4: checked float getters run natively. A getter whose result
// satisfies every contract yields Ok(T); a violating result is
// Err(ContractError.Violation { Kind, DeclarationIndex }) handled as an
// ordinary Result (try or match) and never an unchecked T; a getter the
// type-level contracts cannot violate stays a plain T.
// Rules: rules/library/core-library.md — § 9.4(4); rules/types/contracts.md — § 13.1.
func TestFloatCheckedGettersRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"measure_test.sec": floatCheckedGetterTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		`PASS          measure "abs inside the range"`,
		`FAIL          measure "abs violates the range"`,
		`PASS          measure "abs failure is an ordinary result"`,
		`PASS          measure "floor stays a member"`,
		`FAIL          measure "floor leaves the members"`,
		`PASS          measure "floor of a closed range stays plain"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Count(text, "unexpected-error: ContractError.Violation") != 2 || strings.Contains(text, "ContractFailure") {
		t.Fatalf("violations must be ContractError results, never a panic:\n%s", text)
	}
}
