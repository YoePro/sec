package main

import (
	"fmt"
	"sort"

	lspserver "sec/internal/lsp/server"
)

// referencesForSource projects references from the shared compiler snapshot.
// The requested text is authoritative for the active file even when a direct
// caller has not inserted that file into the overlay or saved it on disk.
// Rules: rules/tooling/lsp.md — §§5.3,14,15.
func referencesForSource(uri string, text string, pos position, includeDeclaration bool, overlays ...sourceOverlay) []location {
	locations, values := symbolLocations(uri, text, pos, includeDeclaration, overlays...)
	if len(values) == 0 {
		return locations
	}
	locations = append(locations, values...)
	sortLocations(locations)
	return locations
}

// symbolLocations finds the references of the symbol at pos. The values that name
// it inside an MLIR body come separately, because they are spelled differently.
// Rules: rules/tooling/lsp.md — §§5.3,14,15,37.
func symbolLocations(uri string, text string, pos position, includeDeclaration bool, overlays ...sourceOverlay) (locations []location, values []location) {
	defer func() {
		if recover() != nil {
			locations, values = []location{}, nil
		}
	}()

	program := parseProgramForLSP(uri, text)
	if program == nil {
		return []location{}, nil
	}
	path := pathFromURI(uri)
	overlay := firstSourceOverlay(overlays)
	program, analyzer, release := cachedLSPAnalysis(uri, text, program, firstSourceOverlay(overlays))
	defer release()

	pos, _, _ = mlirValueSource(uri, text, pos)
	use, ok := sourceTokenAtPosition(uri, text, pos)
	if !ok {
		return []location{}, nil
	}
	definitions := uniqueDefinitionTokens(analyzer.DefinitionsAt(use.File, use.Line, use.Column))
	if len(definitions) != 1 {
		return []location{}, nil
	}
	definition := definitions[0]

	files := map[string]bool{}
	if path != "" {
		files[normalizedSourcePath(path)] = true
	}
	for _, statement := range program.Statements {
		token, found := lspStatementTokenForSource(statement)
		if found && token.File != "" {
			files[normalizedSourcePath(token.File)] = true
		}
	}
	seen := map[string]bool{}
	for file := range files {
		data := []byte(text)
		if file != normalizedSourcePath(path) {
			var err error
			data, err = lspserver.ReadSource(file, overlay.Sources)
			if err != nil {
				continue
			}
		}
		fileURI := uriFromPath(file)
		for _, token := range sourceTokens(fileURI, string(data)) {
			bound := uniqueDefinitionTokens(analyzer.DefinitionsAt(token.File, token.Line, token.Column))
			if len(bound) != 1 || !sameSourceToken(bound[0], definition) {
				continue
			}
			if !includeDeclaration && sameSourceToken(token, definition) {
				continue
			}
			rng := tokenRange(string(data), token)
			key := fmt.Sprintf("%s:%d:%d", fileURI, rng.Start.Line, rng.Start.Character)
			if seen[key] {
				continue
			}
			seen[key] = true
			locations = append(locations, location{URI: fileURI, Range: rng})
		}
	}
	sortLocations(locations)
	if parameter, ok := mlirParameterDeclaredAt(program, definition); ok {
		declaringURI := uri
		if definition.File != "" {
			declaringURI = uriFromPath(definition.File)
		}
		for _, rng := range parameter.ranges(sourceTextForToken(uri, text, overlay, definition)) {
			values = append(values, location{URI: declaringURI, Range: rng})
		}
	}
	return locations, values
}

// sortLocations orders locations by file and position.
// Rules: rules/tooling/lsp.md — § 14.
func sortLocations(locations []location) {
	sort.Slice(locations, func(i, j int) bool {
		if locations[i].URI != locations[j].URI {
			return locations[i].URI < locations[j].URI
		}
		return comparePosition(locations[i].Range.Start, locations[j].Range.Start) < 0
	})
}
