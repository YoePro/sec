package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const staticConsumptionPrelude = `module main

type Holder struct {
    arena: Arena,
}

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Use(->value: Token) void {
}

fn Take(->value: Arena) void {
}

fn Keep(->value: Holder) void {
}

static let Global: Token := Token { id: 1 }
static let mut Mutable: Arena
static let Count: int := 3
static let mut Owner: Holder

`

func staticConsumptionErrors(t *testing.T, body string) []Error {
	t.Helper()
	return analyzeSourceRaw(t, staticConsumptionPrelude+body+"\nfn main() int {\n    return 0\n}\n")
}

// MD-130: static storage keeps a valid value for its whole active lifetime.
// Every ordinary move, consuming operation or discard that would empty a
// static Place or an owned projection is the mandatory S1269
// ownership.static-storage-consumption, whatever the mutability or
// copyability (an explicit move of a copyable static is not a copy), and even
// when reinitialization follows or inside unsafe (MD130-01/02, 04, 07, 10,
// 11, 13, 14, 16, 17, 19, 21, 23, 24, 25, 36; MD130-06 for a static in a
// generic function).
// Rules: rules/declarations/static.md — Amendment MD-130; rules/memory/ownership.md — Amendment MD-130.
func TestStaticStorageConsumptionRejected(t *testing.T) {
	for name, tc := range map[string]struct{ body, message string }{
		"call from immutable":     {"fn F() void {\n    Use(<-Global)\n}\n", "cannot move an owned value out of static storage Global"},
		"call from mutable":       {"fn F() void {\n    Take(<-Mutable)\n}\n", "cannot move an owned value out of static storage Mutable"},
		"let move":                {"fn F() void {\n    let local :<- Global\n    discard local\n}\n", "cannot move an owned value out of static storage Global"},
		"return with marker":      {"fn F() Token {\n    return <- Global\n}\n", "cannot move an owned value out of static storage Global"},
		"return without marker":   {"fn F() Token {\n    return Global\n}\n", "cannot move an owned value out of static storage Global"},
		"copyable explicit move":  {"fn F() int {\n    let x :<- Count\n    return x\n}\n", "cannot move an owned value out of static storage Count"},
		"field move":              {"fn F() void {\n    Take(<-Owner.arena)\n}\n", "cannot move an owned value out of static storage Owner.arena"},
		"discard":                 {"fn F() void {\n    discard Global\n}\n", "cannot discard the value of static storage Global"},
		"move then reinit":        {"fn F() void {\n    Take(<-Mutable)\n    let fresh := Arena {}\n    Mutable <- fresh\n}\n", "cannot move an owned value out of static storage Mutable"},
		"whole owner":             {"fn F() void {\n    Keep(<-Owner)\n}\n", "cannot move an owned value out of static storage Owner"},
		"consuming Release":       {"fn F() void {\n    Mutable.Release()\n}\n", "cannot consume the value of static storage Mutable"},
		"function-local static":   {"fn F() void {\n    static let mut Cache: Token := Token { id: 2 }\n    Use(<-Cache)\n}\n", "cannot move an owned value out of static storage Cache"},
		"fixed-array element":     {"static let Pool: Token[2] := [Token { id: 1 }, Token { id: 2 }]\n\nfn F() void {\n    Use(<-Pool[0])\n}\n", "cannot move an owned value out of static storage Pool[0]"},
		"inside unsafe":           {"fn F() void {\n    unsafe {\n        Use(<-Global)\n    }\n}\n", "cannot move an owned value out of static storage Global"},
		"Some construction":       {"fn F() Option[Token] {\n    let o := Some(<-Global)\n    return o\n}\n", "cannot move an owned value out of static storage Global"},
		"discard field":           {"fn F() void {\n    discard Owner.arena\n}\n", "cannot discard the value of static storage Owner.arena"},
		"spawn input":             {"fn F() void {\n    let work := try spawn Use(<-Global) { Err(_) => { return } }\n    discard work\n}\n", "cannot move an owned value out of static storage Global"},
		"generic function static": {"fn G[T](value: T) void {\n    static let mut Cache: Token := Token { id: 2 }\n    Use(<-Cache)\n}\n\nfn F() void {\n    G[int](1)\n}\n", "cannot move an owned value out of static storage Cache"},
		"transactional Append":    {"fn F() Result[void, CollectionError] {\n    let mut values: Token[]\n    try values.Append(<-Global)\n    return Ok()\n}\n", "cannot move an owned value out of static storage Global"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := staticConsumptionErrors(t, tc.body)
			found := 0
			for _, err := range errors {
				if err.ID == diagnostics.StaticStorageConsumption {
					found++
					if !strings.Contains(err.Message, tc.message) || !strings.Contains(err.Help, "valid value throughout its active lifetime") {
						t.Fatalf("diagnostic shape: %+v", err)
					}
				}
			}
			if found != 1 {
				t.Fatalf("want exactly one S1269, got %d in %v", found, errors)
			}
		})
	}
	if definition, ok := diagnostics.Lookup(diagnostics.StaticStorageConsumption); !ok || definition.Name != "ownership.static-storage-consumption" || !definition.Mandatory || definition.DefaultSeverity != diagnostics.SeverityError {
		t.Fatalf("registry entry: %+v", definition)
	}
}

// Copies, borrows and replacement of mutable static storage stay legal,
// including moving an independent owner into it and a None-initialized
// static Option (MD130-08, 12, 15, 27, 31, 35, 38).
// Rules: rules/declarations/static.md — Amendment MD-130.
func TestStaticStorageCopyBorrowReplaceAccepted(t *testing.T) {
	body := `fn Copy() int {
    let x := Count
    return x
}

fn Read() int {
    return Count
}

fn Borrow() bool {
    let view := ref Global
    discard view
    return true
}

fn Replace() void {
    let fresh := Arena {}
    Mutable <- fresh
}

fn ReplaceField() void {
    let fresh := Arena {}
    Owner.arena <- fresh
}

static let mut Active: Option[Token] := None

fn Install() void {
    let t := Token { id: 4 }
    let next := Some(<-t)
    Active <- next
}

fn LocalAfterRead() void {
    let copy := Count
    let local := Arena {}
    Take(<-local)
    discard copy
}
`
	if errors := staticConsumptionErrors(t, body); len(errors) != 0 {
		t.Fatalf("legal static accesses rejected: %v", errors)
	}
}

// Capturing a static by consuming closure capture is rejected by the existing
// non-local capture rule before any transfer (MD130-22).
// Rules: rules/declarations/static.md — § 5A(3); rules/memory/ownership.md — § 16.
func TestStaticStorageConsumingCaptureRejected(t *testing.T) {
	errors := staticConsumptionErrors(t, "fn F() void {\n    let f := capture(<-Global) fn() int { return Global.id }\n    discard f\n}\n")
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "cannot capture non-local declaration Global") {
		t.Fatalf("want the non-local capture error, got %v", errors)
	}
}

// Type-associated static storage is its own static Place root: move-out,
// return, discard and implicit consumption are rejected with the ordinary
// diagnostics, while copies, borrows and replacement stay legal (MD130-05).
// Rules: rules/declarations/static.md — §§ 5A(2)–(4), 6–8.
func TestTypeAssociatedStaticStorage(t *testing.T) {
	prelude := "type Registry struct {\n    id: int,\n}\n\nimpl Registry {\n    static let Default: Token := Token { id: 3 }\n    static let Limit: int := 3\n    static let mut Slot: Arena\n}\n\n"
	for name, tc := range map[string]struct{ body, message string }{
		"move argument":  {"fn F() void {\n    Use(<-Registry.Default)\n}\n", "cannot move an owned value out of static storage Registry.Default"},
		"return":         {"fn F() Token {\n    return Registry.Default\n}\n", "cannot move an owned value out of static storage Registry.Default"},
		"discard":        {"fn F() void {\n    discard Registry.Default\n}\n", "cannot discard the value of static storage Registry.Default"},
		"plain argument": {"fn F() void {\n    Use(Registry.Default)\n}\n", "must use explicit <- ownership transfer"},
		"copy":           {"fn F() void {\n    let t := Registry.Default\n    discard t\n}\n", "cannot copy move-only value Registry.Default"},
		"legal":          {"fn F() int {\n    let x := Registry.Limit\n    let r := ref Registry.Default\n    let fresh := Arena {}\n    Registry.Slot <- fresh\n    return x + r.id\n}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			errors := staticConsumptionErrors(t, prelude+tc.body)
			if tc.message == "" {
				if len(errors) != 0 {
					t.Fatalf("legal accesses rejected: %v", errors)
				}
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.message) {
				t.Fatalf("want one %q, got %v", tc.message, errors)
			}
		})
	}
}

// A property read through static storage yields a fresh value and is not the
// static Place: discarding it stays legal (MD-130 § 2(3)).
// Rules: rules/declarations/static.md — § 5A(4).
func TestStaticStoragePropertyValueNotConsumption(t *testing.T) {
	body := "type Gauge struct {\n    level: int,\n}\n\nimpl Gauge {\n    property Level: int {\n        get {\n            return self.level\n        }\n    }\n}\n\nstatic let Meter: Gauge := Gauge { level: 1 }\n\nfn F() void {\n    discard Meter.Level\n}\n"
	if errors := staticConsumptionErrors(t, body); len(errors) != 0 {
		t.Fatalf("property value discard rejected: %v", errors)
	}
}
