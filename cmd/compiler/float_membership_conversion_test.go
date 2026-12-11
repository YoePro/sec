package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// MD-150 § 4: a runtime conversion into a float membership type runs
// natively as an exact bit-pattern test; a non-member and NaN (not listed)
// fail through ConversionError.
// Rules: rules/types/contracts.md — §§ 12, 13.1; rules/library/core-library.md — § 9.4(4).
func TestFloatMembershipConversionRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"pick_test.sec": `module pick

type Pick float64 in [0.5, 1.5]

fn ToPick(x: float64) Result[Pick, ConversionError] {
    let p := try Pick(x)
    return Ok(p)
}

test "member converts" {
    let p := try ToPick(1.5)
    testing.Expect(float64(p) == 1.5)
}

test "non member fails" {
    match ToPick(1.0) {
        Ok(_) => {
            testing.Expect(false)
        }
        Err(_) => {}
    }
}

test "nan fails" {
    match ToPick(float64.NaN) {
        Ok(_) => {
            testing.Expect(false)
        }
        Err(_) => {}
    }
}
`})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != 0 {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	if !strings.Contains(out.String(), "3 selected: 3 passed") {
		t.Fatalf("unexpected summary:\n%s", out.String())
	}
}
