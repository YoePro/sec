package sema

import (
	"reflect"
	"testing"

	"sec/internal/layout"
)

// TestSharedStorableExclusions derives failures from actual resolved source
// types, preserving stored field/variant paths and concrete generic identity.
// Rules: rules/concurrency/ipc.md — §§7.2,148.
func TestSharedStorableExclusions(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
type Text string
type Borrow ref int
type MutableBorrow ref mut int
type Pointer RawPtr[byte]
type NestedPointer Pointer
type Dynamic int[]
type View ref int[]
type TextView StringView
type Values list[int]
type Lookup map[int, int]
type Unique set[int]
type BoundedSet set[int, 4]
type Vector vector[int, 4]
type Handle struct { id: int, }
impl Handle { free {} }
type AliasHandle Handle
type Payload struct { first: int, name: string, last: RawPtr[int], }
type Box[T] struct { item: T, }
type Concrete Box[Pointer]
type Nested Box[Box[Borrow]]
type Fixed Borrow[3]
type EmptyFixed Borrow[0]
type Choice union { Empty, Value { view: ref int, }, Owned(Handle) }
type Optional Option[Borrow]
type Failure union error { Detail(Handle) }
type Fallible Result[int, Failure]
enum TextEnum string { Item = "item" }
type Recursive struct { next: Owner[Recursive], }
type Reservation PreparedOwner[int]
type Callback fn(int) int
type Phantom[T] struct { value: int, }
type Plain struct { a: int, b: uint64[3], }
type PlainBox Box[int]
type PlainNested Box[Box[int]]
enum ScalarEnum uint16 { First, Last }
type PlainOption Option[int]
enum FailureCode error { Failed }
type PlainResult Result[ScalarEnum, FailureCode]
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, test := range []struct {
		name      string
		exclusion SharedStorableRejection
		path      []string
	}{
		{"Text", SharedStorableOwnedStorage, nil},
		{"Borrow", SharedStorableLocalReference, nil},
		{"MutableBorrow", SharedStorableLocalReference, nil},
		{"Pointer", SharedStorableLocalAddress, nil},
		{"NestedPointer", SharedStorableLocalAddress, nil},
		{"Dynamic", SharedStorableOwnedStorage, nil},
		{"View", SharedStorableLocalReference, nil},
		{"TextView", SharedStorableLocalReference, nil},
		{"Values", SharedStorableOwnedStorage, nil},
		{"Lookup", SharedStorableOwnedStorage, nil},
		{"Unique", SharedStorableOwnedStorage, nil},
		{"BoundedSet", SharedStorableOwnedStorage, nil},
		{"Vector", SharedStorableOwnedStorage, nil},
		{"Handle", SharedStorableCustomDestruction, nil},
		{"AliasHandle", SharedStorableCustomDestruction, nil},
		{"Payload", SharedStorableOwnedStorage, []string{"Payload", "name"}},
		{"Concrete", SharedStorableLocalAddress, nil},
		{"Nested", SharedStorableLocalReference, nil},
		{"Fixed", SharedStorableLocalReference, nil},
		{"EmptyFixed", SharedStorableLocalReference, nil},
		{"Choice", SharedStorableLocalReference, []string{"Choice", "Value.view"}},
		{"Optional", SharedStorableLocalReference, nil},
		{"Fallible", SharedStorableCustomDestruction, nil},
		{"TextEnum", SharedStorableOwnedStorage, []string{"TextEnum", "enum carrier"}},
		{"Recursive", SharedStorableResourceOwner, []string{"Recursive", "next"}},
		{"Reservation", SharedStorableResourceOwner, nil},
		{"Callback", SharedStorableLocalAddress, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			typ := a.Types()[test.name]
			fact := SharedStorableExclusions(typ)
			if fact.Availability != layout.IPCUnsupported || fact.Exclusion != test.exclusion || fact.Reason == "" || len(fact.Path) == 0 || fact.TypeIdentity != canonicalTypeIdentity(typ) {
				t.Fatalf("%+v", fact)
			}
			if test.path != nil && !reflect.DeepEqual(fact.Path, test.path) {
				t.Fatalf("path %v, want %v", fact.Path, test.path)
			}
			again := SharedStorableExclusions(typ)
			fact.Path[0] = "mutated"
			if !reflect.DeepEqual(again, SharedStorableExclusions(typ)) {
				t.Fatal("query result aliases another query or input")
			}
		})
	}
	// No local layout, copyability or absence of cleanup is a shared ABI proof.
	for _, name := range []string{"int", "byte", "bool", "decimal128", "Plain", "PlainBox", "PlainNested", "ScalarEnum", "PlainOption", "PlainResult", "Phantom"} {
		fact := SharedStorableExclusions(a.Types()[name])
		if fact.Availability != layout.IPCUnknown || fact.Exclusion != "" || fact.Reason == "" {
			t.Fatalf("%s gained a shared representation: %+v", name, fact)
		}
	}
}

// TestSharedStorableExclusionsResources uses the existing opaque lifecycle
// classifier, rather than resource-looking names or noCopy alone.
// Rules: rules/concurrency/ipc.md — §7.2; rules/memory/destruction.md — §3.
func TestSharedStorableExclusionsResources(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
type UserTask struct { id: int, }
type Handle[T] struct { data: T, }
type NamedTask Task[int]
type NamedThread Thread[int]
type NamedArena Arena
type NamedGuard MutexGuard[int]
type NamedContext Context
type NamedSource ContextSource
type NamedTLS ThreadLocal[int]
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, name := range []string{"NamedTask", "NamedThread", "NamedArena", "NamedGuard", "NamedContext", "NamedSource", "NamedTLS"} {
		fact := SharedStorableExclusions(a.Types()[name])
		if fact.Availability != layout.IPCUnsupported || fact.Exclusion != SharedStorableResourceOwner {
			t.Fatal(name, fact)
		}
	}
	for _, name := range []string{"UserTask", "Handle"} {
		if fact := SharedStorableExclusions(a.Types()[name]); fact.Availability != layout.IPCUnknown {
			t.Fatal(name, fact)
		}
	}
}

// TestSharedStorableExclusionsUncertainty ensures incomplete stored edges do
// not mask a later known exclusion; only stored generic parameters matter.
// Rules: rules/concurrency/ipc.md — §§7.2,148.
func TestSharedStorableExclusionsUncertainty(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
type Pending[T] struct { first: T, second: RawPtr[int], }
type Reverse[T] struct { first: RawPtr[int], second: T, }
type Variant[T] union { Unresolved(T), Bad(string) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, name := range []string{"Pending", "Reverse", "Variant"} {
		fact := SharedStorableExclusions(a.Types()[name])
		if fact.Availability != layout.IPCUnsupported {
			t.Fatal(name, fact)
		}
	}
	// These are defensive metadata queries, not new accepted source types.
	cyclic := Type{Name: "Cycle", Kind: StructType}
	cyclic.Fields = []StructField{{Name: "next", Type: cyclic}}
	if fact := SharedStorableExclusions(cyclic); fact.Availability != layout.IPCUnknown {
		t.Fatal(fact)
	}
	for _, typ := range []Type{{Kind: InvalidType}, {Kind: GenericType, Name: "T"}, {Kind: ArrayType, ArrayShape: ArrayShapeFixed}} {
		if fact := SharedStorableExclusions(typ); fact.Availability != layout.IPCUnknown {
			t.Fatal(fact)
		}
	}
}

// TestSharedStorableExclusionsMetadata checks defensive unresolved graphs and
// resolved enum carriers without inventing identities from resource-like names.
// Rules: rules/concurrency/ipc.md — §§7.2,148; rules/types/types.md — Named types.
func TestSharedStorableExclusionsMetadata(t *testing.T) {
	integer := builtinType("int")
	borrowed := Type{Kind: SliceType, Element: &integer}
	custom := Type{Name: "ForeignBacking", Module: "dependency", Kind: IntType, Named: true, CustomFree: true}
	for _, typ := range []Type{
		borrowed,
		{Name: "RemoteEnum", Module: "dependency", Kind: EnumType, EnumCarrier: &custom},
		{Name: "NonCopyable", Kind: StructType, ExplicitlyNonCopyable: true, Fields: []StructField{{Name: "borrow", Type: borrowed}}},
	} {
		fact := SharedStorableExclusions(typ)
		if fact.Availability != layout.IPCUnsupported || fact.Reason == "" {
			t.Fatal(fact)
		}
	}
	// Copy prohibition alone does not establish a resource or shared layout.
	if fact := SharedStorableExclusions(Type{Name: "NonCopyable", Kind: StructType, ExplicitlyNonCopyable: true}); fact.Availability != layout.IPCUnknown {
		t.Fatal(fact)
	}
	alias := Type{Name: "AliasCycle", Module: "dependency", Kind: StructType, Named: true}
	alias.NamedBase = &alias
	if fact := SharedStorableExclusions(alias); fact.Availability != layout.IPCUnknown {
		t.Fatal(fact)
	}
	// A recursion guard on the first field must not mask a later known borrow.
	cyclic := Type{Name: "Cycle", Kind: StructType}
	cyclic.Fields = []StructField{{Name: "next", Type: cyclic}, {Name: "borrow", Type: borrowed}}
	fact := SharedStorableExclusions(cyclic)
	if fact.Availability != layout.IPCUnsupported || !reflect.DeepEqual(fact.Path, []string{"Cycle", "borrow"}) {
		t.Fatal(fact)
	}
}
