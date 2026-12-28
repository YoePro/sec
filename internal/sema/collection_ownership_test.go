package sema

import (
	"slices"
	"strings"
	"testing"
)

const collectionOwnershipPrelude = `module main
type H struct { id: int }
fn Note(v: int) void { discard v }
impl H { free { Note(self.id) } }
type Values list[int]
type Bag struct { items: list[int] }
type Nested struct { bag: Bag, id: int }
type Lookup map[int, H]
type Tree struct { id: int, kids: list[Tree] }
`

// A list, map, set or run-time shaped tensor owns storage, so it only moves and
// always needs an end, also behind a named type, in a field, an Option or an
// array. A shaped value with constant extents follows its elements.
//
// Rules:
//   - rules/memory/copy_move.md — §§ 4.2, 4.6
//   - rules/memory/destruction.md — § 3.3
//   - rules/collections/shaped-types.md — §§ 3.1–3.4
func TestCollectionOwnershipClassification(t *testing.T) {
	for _, test := range []struct {
		spelling string
		copy     CopyClassification
		trivial  bool
		plan     DestructionPlanKind
		parts    int
	}{
		// A dynamic list ends as its T[] owner does (layout.md § 21(7a)).
		{"list[int]", CopyMoveOnly, false, DestructionDynamicArray, 0},
		{"list[H]", CopyMoveOnly, false, DestructionDynamicArray, 0},
		{"list[H, 4]", CopyMoveOnly, false, DestructionCollection, 1},
		{"map[int, H]", CopyMoveOnly, false, DestructionCollection, 2},
		{"set[int]", CopyMoveOnly, false, DestructionCollection, 1},
		{"set[int, 4]", CopyMoveOnly, false, DestructionCollection, 1},
		{"Values", CopyMoveOnly, false, DestructionCollection, 1},
		{"Lookup", CopyMoveOnly, false, DestructionCollection, 2},
		{"Bag", CopyMoveOnly, false, DestructionStruct, 0},
		{"Nested", CopyMoveOnly, false, DestructionStruct, 0},
		{"Tree", CopyMoveOnly, false, DestructionStruct, 0},
		{"Option[list[int]]", CopyMoveOnly, false, DestructionVariant, 0},
		{"Values[2]", CopyMoveOnly, false, DestructionFixedArray, 0},
		{"tensor[int, Shape[2]]", CopyMoveOnly, false, DestructionCollection, 1},
		{"tensor[int, 2, 2]", CopyTrivial, true, DestructionTrivial, 0},
		{"vector[int, 3]", CopyTrivial, true, DestructionTrivial, 0},
		{"vector[H, 3]", CopyMoveOnly, false, DestructionCollection, 1},
		{"matrix[H, 2, 2]", CopyMoveOnly, false, DestructionCollection, 1},
		{"ref list[int]", CopyTrivial, true, DestructionTrivial, 0},
	} {
		t.Run(test.spelling, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzerRaw(t, collectionOwnershipPrelude+"type Probe struct { value: "+test.spelling+" }\n")
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			typ := analyzer.types["Probe"].Fields[0].Type
			plans := ResolveDestructionPlans(typ)
			root, _ := plans.Plan(plans.Root)
			if got := CopyClassificationOf(typ); got != test.copy {
				t.Errorf("copy classification %s, want %s", got, test.copy)
			}
			if TriviallyDestructible(typ) != test.trivial || root.Kind != test.plan || len(root.Parts) != test.parts {
				t.Errorf("trivial %t, plan %s with %d parts; want %t, %s, %d", TriviallyDestructible(typ), root.Kind, len(root.Parts), test.trivial, test.plan, test.parts)
			}
		})
	}
}

// Ending a collection ends its elements, so their `free` is part of the effects
// and an implicit copy of the collection is refused.
//
// Rules:
//   - rules/memory/copy_move.md — § 4.6
//   - rules/memory/destruction.md — §§ 3.3, 15.4
//   - rules/foundations/attributes.md — §§ 57–59
func TestCollectionOwnershipUse(t *testing.T) {
	const loud = "type Loud struct { id: int }\nimpl Loud { free { panic \"end\" } }\n"
	for _, test := range []struct{ name, source, want string }{
		{"copy", "fn F(a: list[int]) void {\n    let b := a\n    discard b\n}", "use explicit move syntax"},
		{"copy of a named map", "fn F(a: Lookup) void {\n    let b := a\n    discard b\n}", "use explicit move syntax"},
		{"copy of a holder", "fn F(a: Bag) void {\n    let b := a\n    discard b\n}", "use explicit move syntax"},
		{"move", "fn F(a: list[int]) void {\n    let b :<- a\n    discard b\n}", ""},
		{"use after move", "fn F(a: set[int]) void {\n    let b :<- a\n    discard b\n    discard a.Len\n}", "a"},
		{"shared", "fn See(a: ref list[int]) uint { return a.Len }\nfn F(a: list[int]) uint { return See(ref a) + See(ref a) }", ""},
		{"quiet elements", "@noPanic\nfn F(-> a: list[int]) void { discard a }", ""},
		{"panicking elements", loud + "@noPanic\nfn F(-> a: list[Loud]) void { discard a }", "does not satisfy @noPanic"},
		{"panicking values", loud + "@noPanic\nfn F(-> a: map[int, Loud]) void { discard a }", "does not satisfy @noPanic"},
		{"panicking at scope exit", loud + "@noPanic\nfn F(-> a: list[Loud]) uint { return a.Len }", "does not satisfy @noPanic"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeSourceWithAnalyzerRaw(t, collectionOwnershipPrelude+test.source+"\n")
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				return
			}
			if len(errors) == 0 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("got %v, want %q", errors, test.want)
			}
		})
	}
}

// Every compiler-known aggregate has a decided classification: the listed ones
// end a resource or a lifecycle, and each other one is a plain value. A new
// compiler-known type has to be placed in one of the lists.
//
// Rules:
//   - rules/memory/destruction.md — §§ 3.1(1), 3.3
//   - rules/memory/arena.md — § 46; rules/memory/owner.md — §§ 2, 6
//   - rules/concurrency/cancellation.md — §§ 35–36; rules/concurrency/events.md — § 6(3)
func TestCompilerKnownTypesHaveDecidedDestruction(t *testing.T) {
	ending := []string{"Arena", "Channel", "Context", "ContextSource", "MessageTicket", "Mutex", "MutexGuard", "Owner",
		"PreparedOwner", "Receiver", "Sender", "Subscription", "Task", "Thread", "ThreadAttachment",
		"list", "map", "set", "tensor", "ChannelRevocableSendResult"}
	plain := []string{"Atomic", "Axes", "AxisList", "BuildInfo", "ChannelOptions", "ChannelRevokeResult", "ChannelSendResult",
		"ChannelTryReceiveResult", "ChannelTrySendResult", "CompareExchangeResult", "ContractError", "ConversionError", "CpuSet",
		"Event", "EventStorage", "EventSubscribeResult", "Instant", "Map", "MemorySpace", "Option", "OwnerCreationError",
		"PanicInfo", "ProcessObserver", "SenderID", "Set", "Shape", "Strides", "StringError", "TaskContext", "TaskOutcome",
		"ThreadConfig", "ThreadContext", "ThreadID", "ThreadLocal", "ThreadObserver", "ThreadSetting", "ThreadStorage",
		"ThreadTermination", "Vec", "date", "datetime", "duration", "matrix", "tensor_view", "time", "vector"}
	types := builtinTypes()
	argument := types["int"]
	for name, typ := range types {
		if typ.Kind != StructType && typ.Kind != UnionType {
			continue
		}
		if len(typ.GenericParameters) != 0 || len(typ.TypeArgs) != 0 || slices.Contains([]string{"list", "map", "set", "tensor"}, name) {
			typ = instantiateCompilerKnownType(typ, argument, argument)
		}
		ends := !TriviallyDestructible(typ)
		if ends != slices.Contains(ending, name) || !ends && !slices.Contains(plain, name) {
			t.Errorf("%s needs an end: %t; it is missing from the matching list", name, ends)
		}
		if ends && CopyClassificationOf(typ) == CopyTrivial {
			t.Errorf("%s ends something and may still be copied implicitly", name)
		}
	}
}
