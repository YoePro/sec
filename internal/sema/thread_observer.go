package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportThreadObserverConstruction prevents fabricated observation state.
// Observe is the infallible owner operation; there is no public constructor.
// Rules: rules/concurrency/threads.md §§40–42.
func (a *Analyzer) reportThreadObserverConstruction(token lexer.Token, literal bool) {
	form := "source constructor"
	if literal {
		form = "source struct constructor"
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.ThreadObserverInvalidOperation,
		"Obtain a ThreadObserver[T] through owner.Observe(); copying it copies only observation metadata, never the owner's lifecycle or result payload.",
		"ThreadObserver has no %s; its representation is runtime-private", form)
}

// rejectThreadObserverMember keeps observation separate from owner authority
// and reports the target-metadata implementation boundary without inventing a
// portable ThreadPlatform representation.
// Rules: rules/concurrency/threads.md §§26,40–43; compiler_pipeline.md §32.
func (a *Analyzer) rejectThreadObserverMember(typ Type, name string, token lexer.Token) bool {
	if !isThreadObserverType(typ) {
		return false
	}
	if name == "Platform" {
		a.addErrorAtTokenWithMetadata(token, diagnostics.CompilerCapabilityUnavailable,
			"A complete selected-target ThreadPlatform declaration is required before exposing thread platform metadata.",
			"compiler capability unavailable: ThreadObserver.Platform target declaration")
		return true
	}
	switch name {
	case "Value", "Panic", "Termination", "Start", "RequestCancel", "Observe":
		a.addErrorAtTokenWithMetadata(token, diagnostics.ThreadObserverInvalidOperation,
			"Keep the owning Thread[T] handle for lifecycle operations and terminal payload access. ThreadObserver[T] exposes only read-only ID, Name, Status and target-resolved Platform metadata.",
			"ThreadObserver has no owner capability %s", name)
		return true
	}
	return false
}
