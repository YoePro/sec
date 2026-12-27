package sema

import (
	"strings"
	"testing"
)

const foreignProtocolPrelude = `module main
type E enum error { Failed }
extern "C" fn status() int32
extern "C" fn address() RawPtr[int32]
`

// A foreign status or null is what the declaration says, a number or an
// address. Nothing reads it as a Result, an Option or a truth value; a wrapper
// writes that step itself.
// Rules: rules/platform/ffi.md — §§ 38-39, 46.
func TestForeignFailureProtocolsStayRaw(t *testing.T) {
	for _, test := range []struct{ name, body, message string }{
		{"try on a status", "fn X() Result[int32, E] {\n let v := try status()\n return Ok(v)\n}", "try requires"},
		{"try on an address", "fn X() Result[void, E] {\n let v := try address()\n discard v\n return Ok()\n}", "try requires"},
		{"address as Option", "fn X() Option[RawPtr[int32]] { return address() }", "must return Option[RawPtr[int32]]"},
		{"status as Result", "fn X() Result[int32, E] { return status() }", "must return Ok(...) or Err(...)"},
		{"status matched as Result", "fn X() int {\n match status() {\n Ok(v) => {\n discard v\n return 1\n }\n Err(_) => { return 0 }\n }\n}", "requires Result subject"},
		{"address matched as Option", "fn X() int {\n match address() {\n Some(v) => {\n discard v\n return 1\n }\n None => { return 0 }\n }\n}", "requires a union, Result, or Option subject"},
		{"status as condition", "fn X() int {\n if status() { return 1 }\n return 0\n}", "condition must be bool, got int32"},
		{"address as condition", "fn X() int {\n if address() { return 1 }\n return 0\n}", "condition must be bool, got RawPtr[int32]"},
		{"declared Result", "extern \"C\" fn wrapped() Result[int32, E]", "cannot cross the C ABI boundary"},
		{"declared Option", "extern \"C\" fn wrapped() Option[RawPtr[int32]]", "cannot cross the C ABI boundary"},
		{"wrapper normalizes a status", "fn X() Result[int32, E] {\n let v := status()\n if v < 0 { return Err(E.Failed) }\n return Ok(v)\n}", ""},
		{"wrapper normalizes null", "fn X() Option[RawPtr[int32]] {\n let v := address()\n unsafe {\n if v is null { return None }\n }\n return Some(v)\n}", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkForeignBoundary(t, foreignProtocolPrelude+test.body+"\n", test.message)
		})
	}
}

const foreignOwnerPrelude = `module main
type E enum error { Closed }
unsafe extern "C" fn rawFree(p: RawPtr[int32]) void
unsafe extern "C" fn rawRetain(p: RawPtr[int32]) RawPtr[int32]
unsafe extern "C" fn rawClose(p: RawPtr[int32]) int32
unsafe extern "C" fn rawTake(p: RawPtr[int32]) int32
extern "C" fn rawOpen() RawPtr[int32]
type Handle struct { raw: RawPtr[int32], owned: bool }
impl Handle {
    free { if owned { unsafe { rawFree(raw) } } }
    fn Retain() Handle { unsafe { return Handle { raw: rawRetain(raw), owned: true } } }
}
fn Close(->h: Handle) Result[void, E] {
    let mut own :<- h
    own.owned = false
    unsafe { if rawClose(own.raw) != 0 { return Err(E.Closed) } }
    return Ok()
}
fn Give(->h: Handle) Option[Handle] {
    let mut own :<- h
    unsafe { if rawTake(own.raw) != 0 { return Some(<-own) } }
    own.owned = false
    return None
}
`

// A foreign resource is owned by a nominal Sec type and by nothing else: an
// address never becomes an owner by itself, a copy never retains, an explicit
// retain gives a second owner, and a closing or transferring wrapper takes its
// owner once and may hand it back.
// Rules: rules/platform/ffi.md — §§ 35-38; rules/memory/copy_move.md — MoveOnly.
func TestForeignResourcesHaveNominalOwners(t *testing.T) {
	for _, test := range []struct{ name, body, message string }{
		{"address returned as owner", "fn X() Handle { return rawOpen() }", "must return Handle, got RawPtr[int32]"},
		{"address stored as owner", "fn X() void {\n let h: Handle := rawOpen()\n discard h\n}", "cannot initialize Handle with RawPtr[int32]"},
		{"owner passed as address", "fn X(->h: Handle) void {\n unsafe { discard rawTake(h) }\n}", "must be RawPtr[int32], got Handle"},
		{"copy never retains", "fn X(->h: Handle) void {\n let other := h\n discard other\n}", "cannot copy move-only value h"},
		{"copy through a reference", "fn X(h: ref Handle) void {\n let other := *h\n discard other\n}", "cannot copy referent *h"},
		{"explicit retain", "fn X(h: ref Handle) void {\n let other := h.Retain()\n discard other\n}", ""},
		{"close a borrowed owner", "fn X(h: ref Handle) void { discard Close(<-h) }", "must be Handle, got ref Handle"},
		{"close twice", "fn X(->h: Handle) void {\n discard Close(<-h)\n discard Close(<-h)\n}", "value h was consumed by call"},
		{"use after close", "fn X(->h: Handle) bool {\n discard Close(<-h)\n return h.owned\n}", "value h was consumed by call"},
		{"refused transfer gives the owner back", "fn X(->h: Handle) void {\n match Give(<-h) {\n Some(back) => { discard Close(<-back) }\n None => { }\n }\n}", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkForeignBoundary(t, foreignOwnerPrelude+test.body+"\n", test.message)
		})
	}
}

// checkForeignBoundary analyzes source and expects no error, or one that says
// message.
// Rules: rules/platform/ffi.md — §§ 35-39.
func checkForeignBoundary(t *testing.T, source, message string) {
	t.Helper()
	_, errors := analyzeSourceWithAnalyzerRaw(t, source)
	if message == "" {
		if len(errors) != 0 {
			t.Fatal(errors)
		}
		return
	}
	for _, problem := range errors {
		if strings.Contains(problem.Message, message) {
			return
		}
	}
	t.Fatalf("errors = %v, want %q", errors, message)
}

// A guarantee on an extern declaration is recorded as trusted, once for each
// contract, and without one every effect of the call stays unknown. An unsafe
// block changes neither.
// Rules: rules/platform/ffi.md — § 42.
func TestForeignEffectContractsAreTrustedSeparately(t *testing.T) {
	for _, contract := range []struct {
		name, id string
		trusted  func(Function) bool
	}{
		{"noAlloc", "S1108", func(f Function) bool { return f.TrustedNoAlloc }},
		{"noBlock", "S1116", func(f Function) bool { return f.TrustedNoBlock }},
		{"noPanic", "S1092", func(f Function) bool { return f.TrustedNoPanic }},
	} {
		for _, declared := range []string{"noAlloc", "noBlock", "noPanic", ""} {
			t.Run(contract.name+" from "+declared, func(t *testing.T) {
				attribute := ""
				if declared != "" {
					attribute = "@" + declared + "\n"
				}
				analyzer, errors := analyzeSourceWithAnalyzerRaw(t, "module main\n"+attribute+"unsafe extern \"C\" fn native() int32\n@"+contract.name+"\nfn X() int32 { unsafe { return native() } }\n")
				holds := declared == contract.name
				if holds && len(errors) != 0 || !holds && (len(errors) != 1 || errors[0].ID != contract.id) {
					t.Fatalf("errors = %v", errors)
				}
				if native := analyzer.Functions()["native"]; len(native) != 1 || contract.trusted(native[0]) != holds {
					t.Fatalf("trusted fact = %+v", native)
				}
			})
		}
	}
}
