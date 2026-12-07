package diagnostics

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// explanationFiles keeps documentation grouped by responsibility instead of
// growing the diagnostic identity registry. Source examples may be deliberately
// invalid fragments; tool/configuration faults use explicitly labelled scenarios.
// Rules: rules/tooling/diagnostics.md §§13(6),17.
//
//go:embed explanationdata/*.json
var explanationFiles embed.FS

var additionalExplanationOnce sync.Once
var additionalExplanations map[string]Explanation

// extendedExplanationCatalog loads trusted embedded documentation only when a
// catalog/detail query needs it. Invalid built-in content is a compiler invariant
// violation, never a missing source diagnostic or an invented fallback explanation.
// Rules: rules/tooling/diagnostics.md §§12(7),13(4)–(6),17.
func extendedExplanationCatalog() map[string]Explanation {
	additionalExplanationOnce.Do(func() {
		additionalExplanations = map[string]Explanation{}
		files, err := explanationFiles.ReadDir("explanationdata")
		if err != nil {
			panic(err)
		}
		for _, file := range files {
			data, err := explanationFiles.ReadFile("explanationdata/" + file.Name())
			if err != nil {
				panic(err)
			}
			entries, err := decodeExplanationEntries(data)
			if err != nil {
				panic(fmt.Errorf("invalid embedded explanations %s: %w", file.Name(), err))
			}
			for id, entry := range entries {
				// Use the raw identity table: Lookup snapshots the explanation key
				// and would recursively enter this lazy catalog initialization.
				if _, ok := registry[id]; !ok {
					panic("explanation for unregistered diagnostic " + id)
				}
				if _, ok := additionalExplanations[id]; ok {
					panic("duplicate embedded explanation " + id)
				}
				if _, ok := explanations[id]; ok {
					panic("duplicate built-in explanation " + id)
				}
				additionalExplanations[id] = entry
			}
		}
	})
	return additionalExplanations
}

// decodeExplanationEntries rejects duplicate IDs and unknown documentation fields
// before an edit could silently replace or drop a catalog section.
// Rules: rules/tooling/diagnostics.md §§12(7),13(6).
func decodeExplanationEntries(data []byte) (map[string]Explanation, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return nil, fmt.Errorf("explanations must be a JSON object")
	}
	out := map[string]Explanation{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		id, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("explanation ID is not a string")
		}
		if _, ok := out[id]; ok {
			return nil, fmt.Errorf("duplicate explanation ID %q", id)
		}
		var entry Explanation
		if err := decoder.Decode(&entry); err != nil {
			return nil, err
		}
		out[id] = entry
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing explanation data")
	}
	return out, nil
}
