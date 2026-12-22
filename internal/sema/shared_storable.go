package sema

import "sec/internal/layout"

// SharedStorableRejection names a source-semantic exclusion, separately from
// the unproved canonical shared representation and target support.
// Rules: rules/concurrency/ipc.md — §§7.2,148.
type SharedStorableRejection string

const (
	SharedStorableLocalReference    SharedStorableRejection = "process-local-reference"
	SharedStorableLocalAddress      SharedStorableRejection = "process-local-address"
	SharedStorableOwnedStorage      SharedStorableRejection = "process-local-owned-storage"
	SharedStorableResourceOwner     SharedStorableRejection = "resource-owner"
	SharedStorableCustomDestruction SharedStorableRejection = "custom-destruction"
	SharedStorableNotStoredValue    SharedStorableRejection = "not-a-stored-value"
)

// SharedStorableFacts is a detached negative eligibility result. Unsupported
// has an exclusion and its first relevant stored path. Unknown never grants
// SharedValue construction: absence of exclusions does not define or prove a
// canonical shared representation. This query cannot return Supported.
// Rules: rules/concurrency/ipc.md — §§7.2,148.
type SharedStorableFacts struct {
	TypeIdentity string
	Availability layout.IPCAvailability
	Exclusion    SharedStorableRejection
	Path         []string
	Reason       string
}

// SharedStorableExclusions derives forbidden process-local dependencies through
// named carriers, fixed arrays and every stored aggregate/variant payload. It
// uses canonical resource/destruction facts rather than copyability or ordinary
// native layout. One forbidden alternative invalidates the whole type, even if
// another alternative remains symbolic. Positive shared-representation proof,
// source-operation validation and runtime support have separate owners.
// Rules: rules/concurrency/ipc.md — §§7.2,148;
// rules/memory/destruction.md — §3; rules/types/types.md — Named types.
func SharedStorableExclusions(typ Type) SharedStorableFacts {
	fact := sharedStorableExclusions(typ, []string{typeDisplayName(typ)}, map[string]bool{})
	fact.TypeIdentity = canonicalTypeIdentity(typ)
	return fact
}

// sharedStorableExclusions visits only stored components, in declaration order.
// A recursive or unresolved edge stays Unknown; it never suppresses a proven
// exclusion in another field. The path-local guard distinguishes concrete
// generic instances and does not merge sibling visits.
// Rules: rules/concurrency/ipc.md — §§7.2,148; rules/memory/layout.md — §25;
// rules/concurrency/thread_local.md — §§4,20;
// rules/collections/collections.md — §§13-16.
func sharedStorableExclusions(typ Type, path []string, visiting map[string]bool) SharedStorableFacts {
	unknown := SharedStorableFacts{Availability: layout.IPCUnknown, Path: append([]string(nil), path...), Reason: "canonical fixed-size self-contained shared representation is unproved"}
	reject := func(exclusion SharedStorableRejection, reason string) SharedStorableFacts {
		return SharedStorableFacts{Availability: layout.IPCUnsupported, Exclusion: exclusion, Path: append([]string(nil), path...), Reason: reason}
	}
	if typ.CustomFree {
		return reject(SharedStorableCustomDestruction, "type requires custom free or equivalent resource destruction")
	}
	if compilerKnownRequiresDestruction(typ) {
		return reject(SharedStorableResourceOwner, "type owns a resource or lifecycle obligation")
	}
	switch typ.Kind {
	case ReferenceType, SliceType, StringViewType:
		return reject(SharedStorableLocalReference, "type contains a process-local borrow or view")
	case RawPtrType, FunctionType, ForeignFunctionType:
		return reject(SharedStorableLocalAddress, "type carries a process-local address or callable environment")
	case StringType:
		return reject(SharedStorableOwnedStorage, "string requires process-local owned storage")
	case VoidType, NeverType, UnitDimensionType:
		return reject(SharedStorableNotStoredValue, "type does not denote a materialized stored value")
	}
	key := typeDestructionKey(typ)
	if key != "" {
		if visiting[key] {
			unknown.Reason = "recursive stored representation is unresolved"
			return unknown
		}
		visiting[key] = true
		defer delete(visiting, key)
	}
	descend := func(child Type, label string) SharedStorableFacts {
		childPath := append(append([]string(nil), path...), label)
		return sharedStorableExclusions(child, childPath, visiting)
	}
	if typ.NamedBase != nil {
		return descend(*typ.NamedBase, typeDisplayName(*typ.NamedBase))
	}
	switch typ.Kind {
	case StructType:
		// A TLS key owns process-local attachment/slot identity even though
		// its per-thread payloads are not ordinary stored Fields.
		if typ.Name == "ThreadLocal" && ownsThreadLocalKey(typ, map[*Type]bool{}) {
			return reject(SharedStorableResourceOwner, "type owns a process-local TLS key")
		}
		// These are compiler-owned collection carriers, whose storage semantics
		// are not represented by source-visible Fields (collections.md §§13-16).
		if isCompilerKnownListType(typ) || isCompilerKnownMapType(typ) || isDefaultableEmptySetType(typ) || typ.Name == "vector" && len(typ.TypeArgs) == 1 {
			return reject(SharedStorableOwnedStorage, "owning collection requires process-local backing storage")
		}
		for _, field := range typ.Fields {
			if fact := descend(field.Type, field.Name); fact.Availability == layout.IPCUnsupported {
				return fact
			}
		}
	case ArrayType:
		if arrayShapeOf(typ) == ArrayShapeDynamic {
			return reject(SharedStorableOwnedStorage, "owning array requires process-local backing storage")
		}
		if _, fixed := exactFixedArrayLength(typ); fixed && typ.Element != nil {
			return descend(*typ.Element, "element")
		}
	case UnionType:
		for _, variant := range typ.UnionVariants {
			if variant.Payload != nil {
				if fact := descend(*variant.Payload, variant.Name); fact.Availability == layout.IPCUnsupported {
					return fact
				}
			}
			for _, field := range variant.PayloadFields {
				if fact := descend(field.Type, variant.Name+"."+field.Name); fact.Availability == layout.IPCUnsupported {
					return fact
				}
			}
		}
	case ResultType:
		for index, arg := range typ.TypeArgs {
			label := "Ok"
			if index == 1 {
				label = "Err"
			}
			if fact := descend(arg, label); fact.Availability == layout.IPCUnsupported {
				return fact
			}
		}
	case EnumType:
		// Use the resolved carrier, including nominal layers and custom free;
		// never resolve a foreign carrier name in the caller's module.
		if typ.EnumCarrier != nil {
			return descend(*typ.EnumCarrier, "enum carrier")
		}
		if carrier := builtinType(typ.Underlying); carrier.Kind != InvalidType {
			return descend(carrier, "enum carrier")
		}
	}
	return unknown
}
