package sema

import (
	"strings"
	"testing"
)

const blockExpressionPrelude = `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Sink(-> t: Token) void {
    discard t
}

fn Compute() int {
    return 3
}

`

// MD-157 block expressions in Sema: a return completes the nearest block
// expression, nested block expressions and lambdas keep their own
// boundaries, the result type comes from the explicit returns with ordinary
// contextual typing, a definite panic path needs no value, a return inside an
// unsafe statement within the block completes the block while one directly in
// a function still returns from the function, outer work continues after the
// block, spawn blocks are unchanged, and effects stay with the enclosing
// callable (B01, B02, B10, B12, B15–B21).
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(1)–(6)
func TestBlockExpressionSemantics(t *testing.T) {
	valid := blockExpressionPrelude + `fn Calculate(input: int) int {
    let intermediate := {
        if input == 0 {
            return 1
        }
        return input
    }
    return intermediate + 2
}

fn Nested(input: int) int {
    let outer := {
        let inner := { return input * 2 }
        let f := fn(x: int) int { return x + 1 }
        return f(inner)
    }
    return outer
}

fn Typed() int64 {
    let value: int64 := { return 7 }
    return value
}

fn PanicPath(input: int) int {
    let value := {
        if input < 0 {
            panic "negative"
        }
        return input
    }
    return value
}

fn UnsafeStatementInside(input: int) int {
    let value := {
        let copied := input
        unsafe {
            return copied
        }
    }
    return value
}

fn Argument(input: int) int {
    return Compute() + { return input }
}

fn SpawnUnchanged() Result[Task[int], TaskSpawnError] {
    return spawn {
        let local := { return 4 }
        return local
    }
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid block expressions rejected: %v", errors)
	}

	for name, check := range map[string]struct{ body, want string }{
		"missing result":     {"fn F(input: int) int {\n    let x := {\n        let y := input\n        discard y\n    }\n    return x\n}\n", "block expression can reach its end without returning a value"},
		"fallthrough branch": {"fn F(input: int) int {\n    let x := {\n        if input > 0 {\n            return 1\n        }\n    }\n    return x\n}\n", "block expression can reach its end without returning a value"},
		"bare return":        {"fn F() int {\n    let x := {\n        return\n    }\n    return x\n}\n", "a bare return cannot supply the value of a block expression"},
		"incompatible":       {"fn F(flag: bool) int {\n    let x := {\n        if flag {\n            return 1\n        }\n        return \"a\"\n    }\n    return x\n}\n", "block expression returns string here but int on an earlier path"},
		"local reference":    {"fn F() int {\n    let r := {\n        let local := 5\n        return ref local\n    }\n    return *r\n}\n", "cannot return a reference to local, which ends with the block"},
		"moved on a path":    {"fn F(flag: bool) int {\n    let t := Token { id: 1 }\n    let r := {\n        if flag {\n            Sink(<-t)\n            return 1\n        }\n        return 2\n    }\n    return r + t.id\n}\n", "no longer available"},
		"no panic guarantee": {"@noPanic\nfn F(input: int) int {\n    let x := {\n        return 100 / input\n    }\n    return x\n}\n", "does not satisfy @noPanic"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, blockExpressionPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}

// Local try propagation: an unhandled bodyless try in a block expression
// propagates through the block's Result or Option result (its declared type,
// or the result an earlier or later return establishes) and never past it; a
// block with a scalar result cannot propagate even when the function could,
// a later return with an incompatible error channel is rejected, an untyped
// block cannot infer its channel from Ok(...) alone, a local
// handler resolves the failure, an outer try applies to the completed block
// result, and a lambda inside the block and a block inside defer keep their
// own boundaries (B43–B48).
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)–(5)
//   - rules/errors/errorhandling.md — § 12 amendment
func TestBlockExpressionLocalTryPropagation(t *testing.T) {
	prelude := blockExpressionPrelude + `type ReadError enum error {
    Failed,
}

type OtherError enum error {
    Failed,
}

fn ReadValue() Result[int, ReadError] {
    return Ok(1)
}

fn Find() Option[int] {
    return Some(2)
}

`
	valid := prelude + `fn ResultChannel() Result[int, ReadError] {
    let result: Result[int, ReadError] := {
        let value := try ReadValue()
        return Ok(value)
    }
    return result
}

fn OptionChannel() Option[int] {
    let found: Option[int] := {
        let value := try Find()
        return Some(value + 1)
    }
    return found
}

fn EarlyChannel(flag: bool) Result[int, ReadError] {
    let r := {
        if flag {
            let first: Result[int, ReadError] := Ok(1)
            return first
        }
        let value := try ReadValue()
        return Ok(value)
    }
    return r
}

fn Handled() int {
    let x := {
        let value := try ReadValue() {
            Err(e) => {
                discard e
                return 0
            }
        }
        return value
    }
    return x
}

fn OuterTry() Result[int, ReadError] {
    let x := try {
        return ReadValue()
    }
    return Ok(x)
}

fn LaterChannel(flag: bool) Result[int, ReadError] {
    let r := {
        let value := try ReadValue()
        if flag {
            return ReadValue()
        }
        return Ok(value + 1)
    }
    return r
}

fn LaterOption() Option[int] {
    let found := {
        let v := try Find()
        let next: Option[int] := Some(v + 1)
        return next
    }
    return found
}

fn LambdaBoundary() Result[int, ReadError] {
    let x := {
        let read := fn() Result[int, ReadError] {
            let value := try ReadValue()
            return Ok(value)
        }
        return read()
    }
    return x
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid local try propagation rejected: %v", errors)
	}
	for name, check := range map[string]struct{ body, want string }{
		"scalar block result": {"fn F() Result[int, ReadError] {\n    let x: int := {\n        let value := try ReadValue()\n        return value\n    }\n    return Ok(x)\n}\n", "but this block expression returns int"},
		"later scalar return": {"fn F() Result[int, ReadError] {\n    let x := {\n        let value := try ReadValue()\n        return value\n    }\n    return Ok(x)\n}\n", "but this block expression returns int"},
		"no channel at all":   {"fn F() Result[int, ReadError] {\n    let x := {\n        let value := try ReadValue()\n        return Ok(value)\n    }\n    return x\n}\n", "neither the block's binding nor its returns establish one"},
		"later wrong error":   {"fn Other() Result[int, OtherError] {\n    return Ok(1)\n}\n\nfn F() Result[int, OtherError] {\n    let x := {\n        let value := try ReadValue()\n        discard value\n        return Other()\n    }\n    return x\n}\n", "but this block expression returns Result[int, OtherError]"},
		"untyped Ok":          {"fn F() int {\n    let x := {\n        return Ok(1)\n    }\n    discard x\n    return 0\n}\n", "cannot infer the result type of this block expression from Ok(1)"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, prelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}

// Loop transfers leaving a block expression: a legal break or continue keeps
// its ordinary loop target (a while true whose only exit is a break inside a
// block expression still continues after the loop), supplies no block result
// (an all-transfer block takes its context type), and its moves reach the
// loop exit rather than the block continuation; break outside a loop keeps
// its ordinary error. Inside defer, a block expression opened in the deferred
// body is a local try channel, while a block outside the deferred body is not
// a return target from inside it (B49).
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(5)
//   - rules/control-flow/defer.md — §§15, 17
func TestBlockExpressionLoopTransfers(t *testing.T) {
	prelude := blockExpressionPrelude + `type ReadError enum error {
    Failed,
}

fn ReadValue() Result[int, ReadError] {
    return Ok(1)
}

`
	valid := prelude + `fn Search(limit: int) int {
    let mut i := 0
    while true {
        let step := {
            if i >= limit {
                break
            }
            return i + 1
        }
        i = step
    }
    return i
}

fn SkipOdd(limit: int) int {
    let mut i := 0
    let mut total := 0
    while i < limit {
        i = i + 1
        let value := {
            if i % 2 == 1 {
                continue
            }
            return i
        }
        total = total + value
    }
    return total
}

fn AllTransfer() int {
    let mut count := 0
    while true {
        count = count + 1
        if count > 3 {
            let stop: int := {
                break
            }
            discard stop
        }
    }
    return count
}

fn DeferLocalChannel() int {
    defer {
        let r: Result[int, ReadError] := {
            let v := try ReadValue()
            return Ok(v)
        }
        discard r
    }
    return 0
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid loop transfers rejected: %v", errors)
	}
	for name, check := range map[string]struct{ body, want string }{
		"moved before break":             {"fn F(flag: bool) int {\n    let t := Token { id: 1 }\n    while true {\n        let x := {\n            if flag {\n                Sink(<-t)\n                break\n            }\n            return 1\n        }\n        discard x\n    }\n    return t.id\n}\n", "no longer available"},
		"loop exits through block break": {"fn F(limit: int) int {\n    let mut i := 0\n    while true {\n        let step := {\n            if i >= limit {\n                break\n            }\n            return i + 1\n        }\n        i = step\n    }\n}\n", "function F must return int"},
		"break outside loop":             {"fn F() int {\n    let x := {\n        break\n    }\n    return x\n}\n", "break is only valid inside a loop"},
		"return out of defer":            {"fn F() int {\n    let x := {\n        defer {\n            return 1\n        }\n        return 2\n    }\n    return x\n}\n", "return is not allowed inside defer"},
		"try out of defer":               {"fn F() Result[int, ReadError] {\n    let x: Result[int, ReadError] := {\n        defer {\n            let v := try ReadValue()\n            discard v\n        }\n        return Ok(2)\n    }\n    return x\n}\n", "cannot propagate from inside defer"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, prelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}

// A naked fallible assignment and a test body: the block result channel is
// nearer than the test boundary, and a fallible assignment before the block's
// typed return propagates through that later-established channel.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)–(5)
//   - rules/errors/errorhandling.md — §§ 23, 41, § 12 amendment
func TestBlockExpressionLaterChannelAssignmentAndTest(t *testing.T) {
	valid := tryAssignmentFixture + `
fn Done() Result[void, SetterError] {
	return Ok()
}

fn Assign(vehicle: Vehicle) Result[void, SetterError] {
	let r := {
		try vehicle.Speed = 10
		return Done()
	}
	return r
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("later-channel fallible assignment rejected: %v", errors)
	}
	scalar := tryAssignmentFixture + `
fn Assign(vehicle: Vehicle) Result[void, SetterError] {
	let r := {
		try vehicle.Speed = 10
		return 1
	}
	discard r
	return Ok()
}
`
	joined := ""
	for _, err := range analyzeSourceRaw(t, scalar) {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "naked try assignment propagates SetterError") || !strings.Contains(joined, "this block expression returns int") {
		t.Fatalf("scalar block channel not reported with block wording:\n%s", joined)
	}
	inTest := `module main

type ReadError enum error {
    Failed,
}

fn ReadValue() Result[int, ReadError] {
    return Ok(1)
}

test "block channel in test" {
    let x: int := {
        let v := try ReadValue()
        return v
    }
    discard x
}
`
	joined = ""
	for _, err := range analyzeSourceRaw(t, inTest) {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "this block expression returns int") {
		t.Fatalf("try in a test's block expression bypassed the block channel:\n%s", joined)
	}
}
