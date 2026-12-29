package cbindingplan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"sec/internal/lexer"
	"sec/internal/platform/cbindings"
)

// sourceMeaning hashes the declarations of one binding source: its tokens
// and where a line begins, which the grammar can depend on. Comments,
// indentation, blank lines and the file's name and time are left out. The
// alias surface of a plan follows from these declarations and the C ABI
// model, so a changed target, a new alias and a removed one all change it.
// Rules: MD-021 correction § 8.8(2).
func sourceMeaning(source string) string {
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	tokens, line := lexer.New(source), 0
	for {
		token := tokens.NextToken()
		if token.Type == lexer.EOF {
			break
		}
		if token.Type == lexer.COMMENT {
			continue
		}
		_ = encoder.Encode([]any{token.Type, token.Lexeme, token.Line != line})
		line = token.Line
		if token.EndLine > line {
			line = token.EndLine
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// bindSources replaces the fingerprint of the selected environment by one
// that also covers the declarations of every selected module and the layer
// each one stands on. The order of modules and files never counts.
// Rules: MD-021 correction §§ 8.6(2), 8.8(1)-(3).
func bindSources(resolution *cbindings.Resolution, files []ModuleFile) {
	facts := make([]string, len(files))
	for index, file := range files {
		facts[index] = fmt.Sprintf("%d %q %s", file.Layer, file.Module, file.meaning)
	}
	sort.Strings(facts)
	encoded, _ := json.Marshal([]any{"sec.c-binding-fingerprint/1", resolution.Fingerprint, facts})
	sum := sha256.Sum256(encoded)
	resolution.Fingerprint = hex.EncodeToString(sum[:])
}
