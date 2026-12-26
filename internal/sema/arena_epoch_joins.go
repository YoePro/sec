// Joins relate every reference into an Arena to the epoch of its own path.
// Rules: rules/memory/arena.md — §§ 4.5, 38, 44;
// rules/memory/lifetime_analysis.md — §§ 11.1-11.3.
package sema

// epochShift maps the epochs one path knows to the epochs of a join: the
// current epoch becomes the joined one and every older epoch stays older.
type epochShift struct {
	from, to map[string]int
}

// moves reports whether the shift changes any epoch.
// Rules: rules/memory/arena.md — § 38.
func (s epochShift) moves() bool {
	for domain, epoch := range s.to {
		if s.from[domain] != epoch {
			return true
		}
	}
	return false
}

// epoch translates one epoch of domain.
// Rules: rules/memory/arena.md — § 38(1)-(4).
func (s epochShift) epoch(domain string, epoch int) int {
	joined, known := s.to[domain]
	switch {
	case !known:
		return epoch
	case epoch == s.from[domain]:
		return joined
	case epoch >= joined:
		return joined - 1
	}
	return epoch
}

// alternatives translates the Arena epochs of an origin set.
// Rules: rules/memory/arena.md — §§ 38, 44(1).
func (s epochShift) alternatives(origins []ReferenceOriginAlternative) []ReferenceOriginAlternative {
	if len(origins) == 0 {
		return origins
	}
	shifted := make([]ReferenceOriginAlternative, len(origins))
	for index, origin := range origins {
		if origin.Storage == StorageOriginArena {
			origin.Generation = s.epoch(origin.Name, origin.Generation)
		}
		shifted[index] = origin
	}
	return shifted
}

// holders translates the origins of reference bindings.
// Rules: rules/memory/arena.md — §§ 38, 44(1).
func (s epochShift) holders(origins map[string]Type) map[string]Type {
	shifted := make(map[string]Type, len(origins))
	for name, typ := range origins {
		typ.ReferenceOriginAlternatives = s.alternatives(typ.ReferenceOriginAlternatives)
		if typ.ReferenceOriginStorage == StorageOriginArena {
			typ.ReferenceOriginGeneration = s.epoch(typ.ReferenceOriginName, typ.ReferenceOriginGeneration)
		}
		shifted[name] = typ
	}
	return shifted
}

// contents translates the origins stored in bindings and below them.
// Rules: rules/memory/arena.md — §§ 38, 44(1).
func (s epochShift) contents(origins map[string]localReferenceOrigin) map[string]localReferenceOrigin {
	if origins == nil {
		return nil
	}
	shifted := make(map[string]localReferenceOrigin, len(origins))
	for name, origin := range origins {
		origin = cloneLocalReferenceOrigin(origin)
		origin.Arena = s.alternatives(origin.Arena)
		origin.Contained = s.contents(origin.Contained)
		shifted[name] = origin
	}
	return shifted
}

// relateBranchEpochs prepares branches for a join: a reference that is current
// at the end of its branch is current after it, whatever another branch reset.
// Rules: rules/control-flow/flowcontrol_if.md — §§ 19, 27; rules/memory/arena.md — §§ 38, 44.
func (a *Analyzer) relateBranchEpochs(before map[string]int, branches ...branchAnalysis) []branchAnalysis {
	joined := mergeContinuingArenaGenerations(before, branches...)
	related := make([]branchAnalysis, len(branches))
	for index, branch := range branches {
		shift := epochShift{from: branch.arenaGenerations, to: joined}
		if branch.continues && shift.moves() {
			if branch.referenceOrigins == nil {
				branch.referenceOrigins = captureReferenceOrigins(a.symbols)
			}
			branch.referenceOrigins = shift.holders(branch.referenceOrigins)
			branch.localRefContainers = shift.contents(branch.localRefContainers)
		}
		related[index] = branch
	}
	return related
}

// relateLoopEdges expresses the edges of a loop in the epochs of joined.
// Rules: rules/memory/arena.md — §§ 38, 44; rules/memory/lifetime_analysis.md — § 11.3.
func relateLoopEdges(joined map[string]int, edges []loopEdgeState) []loopEdgeState {
	related := make([]loopEdgeState, len(edges))
	for index, edge := range edges {
		if shift := (epochShift{from: edge.arenaGenerations, to: joined}); shift.moves() {
			edge.referenceOrigins = shift.holders(edge.referenceOrigins)
			edge.localRefContainers = shift.contents(edge.localRefContainers)
		}
		related[index] = edge
	}
	return related
}

// joinedLoopEpochs is the greatest epoch any of the edges reaches.
// Rules: rules/memory/arena.md — § 38.
func joinedLoopEpochs(edges []loopEdgeState) map[string]int {
	joined := map[string]int{}
	for _, edge := range edges {
		mergeArenaGenerationMaxInto(joined, edge.arenaGenerations)
	}
	return joined
}
