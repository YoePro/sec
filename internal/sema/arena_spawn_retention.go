// Arena dependencies retained by a spawned task or thread (P19 § 141).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141;
// rules/concurrency/spawn.md — §§ 12–13; rules/memory/arena.md — §§ 36, 44.
package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
)

// spawnArenaDependency is one Arena-backed input a spawned child may use:
// a binding carrying a current Arena reference origin, or the Arena owner
// itself reached through a reference argument or capture.
type spawnArenaDependency struct {
	Name   string
	Token  lexer.Token
	Domain string
}

// spawnArenaRetention records the Arena dependencies a spawned execution
// retains until completion metadata discharges them: a definite await or
// join of the handle binding. A handle moved anywhere else, or never bound,
// keeps the retention for the rest of the function (conservative).
type spawnArenaRetention struct {
	Spawn        lexer.Token
	Holder       string
	HolderToken  lexer.Token
	Dependencies []spawnArenaDependency
	Escaped      bool
}

// spawnArenaState is the per-function retention bookkeeping.
type spawnArenaState struct {
	retentions  []*spawnArenaRetention
	bySpawn     map[*ast.SpawnExpression]*spawnArenaRetention
	completions map[lexer.Token]bool
	// pending are borrowing spawns of the current statements; handles are the
	// bindings holding a child's borrows; bound marks spawns a let took over.
	pending []*ast.SpawnExpression
	handles map[string]bool
	bound   map[*ast.SpawnExpression]bool
}

// recordSpawnArenaRetention collects the Arena dependencies of a successfully
// typed spawn's child inputs: call arguments and receiver, or a lambda's
// explicit captures. A spawned context never inherits the parent's Arena
// context implicitly (§ 63); only these explicit inputs are retained.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141;
// rules/concurrency/spawn.md — §§ 12(1)–(3), 13(1)–(3).
func (a *Analyzer) recordSpawnArenaRetention(expr *ast.SpawnExpression) {
	if expr == nil || expr.Value == nil || a.spawnArena == nil {
		return
	}
	var roots []any
	switch child := expr.Value.(type) {
	case *ast.CallExpression:
		if member, ok := child.Callee.(*ast.MemberExpression); ok {
			roots = append(roots, member.Object)
		}
		for _, argument := range child.Arguments {
			roots = append(roots, argument)
		}
	case *ast.LambdaExpression:
		for _, capture := range child.Captures {
			if capture.Name != nil {
				roots = append(roots, capture.Name)
			}
		}
	}
	retention := &spawnArenaRetention{Spawn: expr.Token}
	seen := map[string]bool{}
	for _, root := range roots {
		_ = walk.Inspect(root, func(node any) error {
			identifier, ok := node.(*ast.Identifier)
			if !ok || seen[identifier.Value] {
				return nil
			}
			symbol, bound := a.symbols.lookup(identifier.Value)
			if !bound {
				return nil
			}
			if arenaOwnerType(symbol.Type) {
				if domain, _, ok := a.referencedArenaDomain(identifier, symbol); ok || domain != "" {
					seen[identifier.Value] = true
					retention.Dependencies = append(retention.Dependencies, spawnArenaDependency{identifier.Value, identifier.Token, domain})
				}
				return nil
			}
			if !typeCarriesReferenceOrigin(symbol.Type) {
				return nil
			}
			for _, origin := range referenceOriginAlternatives(symbol.Type) {
				if origin.Storage == StorageOriginArena && a.arenaGenerationCurrent(origin.Name, origin.Generation) {
					seen[identifier.Value] = true
					retention.Dependencies = append(retention.Dependencies, spawnArenaDependency{identifier.Value, identifier.Token, origin.Name})
					break
				}
			}
			return nil
		})
	}
	if len(retention.Dependencies) == 0 {
		return
	}
	a.spawnArena.retentions = append(a.spawnArena.retentions, retention)
	a.spawnArena.bySpawn[expr] = retention
}

// arenaOwnerType reports an Arena owner or a reference to one.
// Rules: rules/memory/arena.md — § 4.2.
func arenaOwnerType(typ Type) bool {
	if typ.Kind == ReferenceType && typ.Element != nil {
		typ = *typ.Element
	}
	return typ.Kind != ReferenceType && typ.Name == "Arena"
}

// bindSpawnArenaRetention names the handle binding of `let h := spawn ...`
// or `let h := try spawn ...`, whose await or join discharges the retention.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141.
func (a *Analyzer) bindSpawnArenaRetention(holder string, value ast.Expression) {
	if a.spawnArena == nil || holder == "" {
		return
	}
	if try, ok := value.(*ast.TryExpression); ok {
		value = try.Expression
	}
	spawn, ok := value.(*ast.SpawnExpression)
	if !ok {
		return
	}
	retention := a.spawnArena.bySpawn[spawn]
	if retention == nil {
		return
	}
	if symbol, bound := a.symbols.lookup(holder); bound {
		retention.Holder, retention.HolderToken = holder, symbol.Token
	}
}

// noteSpawnCompletion marks the handle use of an await as completion metadata,
// so the move it commits discharges rather than escapes the retention.
// Rules: rules/concurrency/await.md — § 2; rules/concurrency/spawn.md — § 13(3).
func (a *Analyzer) noteSpawnCompletion(value ast.Expression) {
	if a.spawnArena != nil {
		a.spawnArena.completions[expressionToken(value)] = true
	}
}

// noteSpawnHandleMove marks a retention escaped when its handle moves by any
// operation other than an await: the task may still run elsewhere.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141.
func (a *Analyzer) noteSpawnHandleMove(name string, token lexer.Token) {
	if a.spawnArena == nil || a.spawnArena.completions[token] {
		return
	}
	a.rejectSpawnHandleEscape(name, token)
	for _, retention := range a.spawnArena.retentions {
		if retention.Holder == name {
			retention.Escaped = true
		}
	}
}

// spawnArenaRetentionFor returns a live retention of domain: one whose handle
// is not definitely awaited or joined on the current path.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141;
// rules/concurrency/spawn.md — §§ 12(2)–(3), 13(5).
func (a *Analyzer) spawnArenaRetentionFor(domain string) (*spawnArenaRetention, spawnArenaDependency, bool) {
	if a.spawnArena == nil {
		return nil, spawnArenaDependency{}, false
	}
	for _, retention := range a.spawnArena.retentions {
		if !retention.Escaped && retention.Holder != "" {
			symbol, bound := a.symbols.lookup(retention.Holder)
			if !bound {
				// The handle's scope ended; an unresolved handle is diagnosed there.
				continue
			}
			if symbol.Token == retention.HolderToken {
				if _, joined := a.closedResources[retention.Holder]; joined {
					continue
				}
				if _, moved := a.moved[retention.Holder]; moved && !isConditionallyUnavailable(a.availabilityStates[retention.Holder]) {
					continue
				}
			}
		}
		for _, dependency := range retention.Dependencies {
			if dependency.Domain == domain {
				return retention, dependency, true
			}
		}
	}
	return nil, spawnArenaDependency{}, false
}
