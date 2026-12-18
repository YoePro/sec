package parser

// recoveryCheckpoint captures committed diagnostics, repairs and episode
// ownership before a speculative branch. A causal repair can refer to an older
// diagnostic, so restoring diagnostic count alone cannot remove that repair.
// Rules: rules/compiler/parser_recovery.md §§7.3,16–18.
type recoveryCheckpoint struct {
	errors, warnings, repairs       int
	syntax                          int
	activeEpisode, nextEpisode      int
	episodePrimary                  diagnosticLocation
	hasEpisodePrimary, limitReached bool
}

// checkpointRecovery freezes recovery bookkeeping independently of the lexer
// and grammar context, which remain owned by the speculative caller.
// Rules: rules/compiler/parser_recovery.md §§7.3,16–18.
func (p *Parser) checkpointRecovery() recoveryCheckpoint {
	return recoveryCheckpoint{
		errors: len(p.errors), warnings: len(p.warnings), repairs: len(p.recovery),
		syntax:        len(p.recoveredSyntax),
		activeEpisode: p.activeEpisode, nextEpisode: p.nextEpisode,
		episodePrimary: p.episodePrimary, hasEpisodePrimary: p.hasEpisodePrimary,
		limitReached: p.limitReached,
	}
}

// restoreRecovery removes speculative diagnostics and even repairs whose cause
// predates the branch, then restores the caller's active episode. Looking ahead
// is not a synchronization boundary and cannot sever a causal relationship.
// Rules: rules/compiler/parser_recovery.md §§7.3,16–18.
func (p *Parser) restoreRecovery(checkpoint recoveryCheckpoint) {
	p.rollbackErrors(checkpoint.errors)
	p.warnings = p.warnings[:checkpoint.warnings]
	p.recovery = p.recovery[:checkpoint.repairs]
	p.recoveredSyntax = p.recoveredSyntax[:checkpoint.syntax]
	p.activeEpisode, p.nextEpisode = checkpoint.activeEpisode, checkpoint.nextEpisode
	p.episodePrimary, p.hasEpisodePrimary = checkpoint.episodePrimary, checkpoint.hasEpisodePrimary
	p.limitReached = checkpoint.limitReached
}
