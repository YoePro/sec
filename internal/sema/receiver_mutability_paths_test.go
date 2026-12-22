package sema

import (
	"strings"
	"testing"
)

// Every way a method changes its receiver makes it require a mutable one: a
// mutating method or collection operation on a stored field or element, a bare
// call on the implicit self, and a write in a try handler.
//
// Rules:
//   - rules/declarations/impl.md — §8 "self"
//   - rules/memory/borrowing.md — §7 "Mutability authority"
func TestReceiverMutabilityThroughFieldPaths(t *testing.T) {
	const source = `
module main

type Inner struct { N: int }

impl Inner {
    fn Bump() void {
        self.N += 1
    }

    fn Read() int {
        return self.N
    }
}

type Bag struct { Items: uint[], C: Inner, F: Inner[2] }

fn Fail() Result[int, IndexError] {
    return Err(IndexError.OutOfBounds)
}

impl Bag {
    fn Direct() void {
        self.C.N = 1
    }

    fn M() void {
        BODY
    }
}

fn Use(bag: ref Bag) void {
    bag.M()
}
`
	for body, mutable := range map[string]bool{
		"self.C.Bump()":                 true,
		"C.Bump()":                      true,
		"self.F[1].Bump()":              true,
		"discard self.Items.Append(3u)": true,
		"Items.Clear()":                 true,
		"Direct()":                      true,
		"let value := try Fail() {\n Err(_) => {\n self.C.N = 3\n return\n }\n }\n discard value": true,
		"discard self.C.Read()":  false,
		"discard self.Items.Len": false,
		"discard self.F[0].N":    false,
	} {
		errors := analyzeSourceRaw(t, strings.Replace(source, "BODY", body, 1))
		rejected := len(errors) == 1 && strings.Contains(errors[0].Message, "method M requires mutable receiver")
		if mutable != rejected || !mutable && len(errors) != 0 {
			t.Errorf("%s: mutable receiver required = %v, want %v: %v", body, rejected, mutable, errors)
		}
	}
}

// An operation that changes a collection needs mutable authority over it.
//
// Rules:
//   - rules/memory/borrowing.md — §7 "Mutability authority"
//   - rules/collections/collections.md — §§ 6.7, 13.12
func TestCollectionMutationRequiresMutableReceiver(t *testing.T) {
	for body, message := range map[string]string{
		"let v: int[] := []\n v.Clear()":              "Clear requires a mutable collection; v is not mutable",
		"let v: int[] := []\n discard v.Append(1)":    "Append requires a mutable collection; v is not mutable",
		"let v: int[] := []\n discard v.RemoveAt(0u)": "RemoveAt requires a mutable collection; v is not mutable",
		"h.V.Clear()":                        "Clear requires a mutable collection; h.V is not mutable",
		"let mut v: int[] := []\n v.Clear()": "",
		"m.V.Clear()":                        "",
	} {
		errors := analyzeSourceRaw(t, "module main\ntype T struct { V: int[] }\nfn F(h: ref T, m: ref mut T) void {\n discard h.V.Len\n discard m.V.Len\n "+body+"\n}\n")
		if message == "" && len(errors) != 0 || message != "" && (len(errors) != 1 || errors[0].Message != message) {
			t.Errorf("%q: %v, want %q", body, errors, message)
		}
	}
}
