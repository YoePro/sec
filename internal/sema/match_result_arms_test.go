package sema

import (
	"strings"
	"testing"
)

// A value-producing match that directly supplies a Result return or a typed
// Result initializer gives its arms that Result as context: `Ok(...)` and
// `Err(...)` arms, including the final value of an arm block, construct it.
// The payload is still checked, and without a Result context `Ok` stays
// rejected.
// Rules: rules/corrections/applied/return-context-ownership-forwarding-correction-20260903.md — § 6;
// rules/control-flow/flowcontrol_match.md — § 20(1)–(3), § 21;
// rules/errors/errorhandling.md — § 5 "Ok and Err".
func TestMatchArmsConstructExpectedResult(t *testing.T) {
	valid := `
module main

enum EnvError error {
	Missing,
}

fn Find() Result[Option[int], EnvError] {
	return Ok(None)
}

fn Has() Result[bool, EnvError] {
	let found := try Find()

	return match found {
		Some(_) => Ok(true)
		None => Ok(false)
	}
}

fn Typed(found: Option[int]) Result[bool, EnvError] {
	let r: Result[bool, EnvError] := match found {
		Some(_) => Ok(true)
		None => Err(EnvError.Missing)
	}
	return r
}

fn Mixed(found: Option[int]) Result[int, EnvError] {
	return match found {
		Some(v) => Ok(v)
		None => {
			Log()
			Err(EnvError.Missing)
		}
	}
}

fn Log() void {
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid Result match arms rejected: %+v", errors)
	}

	invalid := `
module main

enum EnvError error {
	Missing,
}

fn Wrong(found: Option[int]) Result[bool, EnvError] {
	return match found {
		Some(_) => Ok(1)
		None => Err(EnvError.Missing)
	}
}

fn Untyped(found: Option[int]) bool {
	let r := match found {
		Some(_) => Ok(true)
		None => Ok(false)
	}
	return true
}
`
	var messages []string
	for _, err := range analyzeSourceRaw(t, invalid) {
		messages = append(messages, err.Message)
	}
	joined := strings.Join(messages, "\n")
	if !strings.Contains(joined, "cannot initialize Result[bool, EnvError] with Ok(int)") {
		t.Errorf("wrong Ok payload accepted:\n%s", joined)
	}
	if strings.Count(joined, "Ok can only be returned from Result-returning function") != 2 {
		t.Errorf("Ok without Result context accepted:\n%s", joined)
	}
}
