package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// MLIRBodyBinding is one entry value of an MLIR body: a source parameter or the
// receiver of a method.
type MLIRBodyBinding struct {
	// Name is the source name, and Value the MLIR name with its `%`.
	Name  string
	Value string
	Token lexer.Token
	Type  Type
	// Consuming says that the body owns the value.
	Consuming bool
	Receiver  bool
	// Mutable says that a receiver may be written through.
	Mutable bool
}

// MLIRBodyBindingsOf lists the entry values of an MLIR body in order. A
// receiver comes first as `%self`; hidden values never appear.
//
// Rules: rules/memory/unsafe.md — §§ 56.3(1), 56.3(2)
func (a *Analyzer) MLIRBodyBindingsOf(function Function) []MLIRBodyBinding {
	var bindings []MLIRBodyBinding
	if function.ImplTarget != "" && !function.Static {
		if target, ok := a.types[function.ImplTarget]; ok {
			bindings = append(bindings, MLIRBodyBinding{Name: "self", Value: "%self", Token: function.Token, Type: target, Receiver: true, Mutable: function.ReceiverMutable})
		}
	}
	for _, parameter := range function.Parameters {
		bindings = append(bindings, MLIRBodyBinding{Name: parameter.Name, Value: MLIRValueName(parameter.Name), Token: parameter.Token, Type: parameter.Type, Consuming: parameter.Consuming})
	}
	return bindings
}

// MLIRValueName spells a Sec name as an MLIR value. A character outside ASCII
// is written as its hexadecimal code point between two `$`, which no Sec name
// contains, so two names never meet.
//
// Rules: rules/memory/unsafe.md — § 56.3(1)
func MLIRValueName(name string) string {
	var value strings.Builder
	value.WriteByte('%')
	for _, character := range name {
		if character < 0x80 {
			value.WriteRune(character)
		} else {
			fmt.Fprintf(&value, "$%X$", character)
		}
	}
	return value.String()
}

// recordMLIRBodyEffects gives the current callable the effects of code that the
// compiler cannot read: it may panic, allocate, block and call anything. Nothing
// is inferred from the absence of facts.
//
// Rules:
//   - rules/memory/unsafe.md — §§ 56.6(3), 56.7(1)
//   - rules/analysis/call_graph.md — "Unknown callable contract"
func (a *Analyzer) recordMLIRBodyEffects(body *ast.MLIRFunctionBody) {
	if a.summaryPass || a.callGraph == nil {
		return
	}
	source := body.Marker
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: source})
	a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: source, UnknownAllocation: true})
	a.callGraph.addBlockEffect(a.currentCallable, BlockEffectSite{Kind: BlockEffectUnknownCallee, Source: source})
}

// recordMLIRBodyReturnOrigin says that a returned reference may refer to any
// argument that carries one, so a caller cannot keep it longer than all of them.
//
// Rules:
//   - rules/memory/unsafe.md — §§ 56.6(1), 56.6(4)
//   - rules/memory/borrowing.md — § 28(3)–(4)
func (a *Analyzer) recordMLIRBodyReturnOrigin(function Function) {
	if !mayHoldBorrow(function.ReturnType) {
		return
	}
	origin, some := argumentOrigins(function)
	if function.ImplTarget != "" && !function.Static {
		receiver := Place{Root: "$receiver", Addressable: true, Mutable: function.ReceiverMutable}
		origin, some = localOriginWithPlaces(origin, append(localOriginPlaces(origin), receiver)), true
	}
	if !some {
		origin = localReferenceOrigin{Unknown: true, Ambiguous: true}
	}
	a.joinFunctionReturnOrigin(origin)
	a.setFunctionReferenceSummary(function)
}
