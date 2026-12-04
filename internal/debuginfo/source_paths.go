package debuginfo

import (
	"fmt"
	"sort"
	"strings"
)

// SourceLookupPath is a debugger lookup/presentation locator, never semantic
// file identity. Its portable internal encoding uses forward slashes; Windows
// drive and UNC paths remain distinct from Unix and relative paths.
// It represents plain paths; editor URI decoding belongs to the calling driver.
// Rules: rules/compiler/debug_information.md §§53–54.
type SourceLookupPath string

// SourcePathMapping replaces one complete source-root prefix. These are internal
// build-policy inputs, not new command-line flags or manifest syntax.
// Rules: rules/compiler/debug_information.md §§54,59.
type SourcePathMapping struct {
	From, To SourceLookupPath
}

// SourcePathMapper is an immutable mapping policy, independent of host cwd,
// filesystem, symlink resolution, environment variables and traversal order.
// Rules: rules/compiler/debug_information.md §§53–54,59.
type SourcePathMapper struct {
	mappings []SourcePathMapping
}

// NewSourcePathMapper validates the whole policy before publishing it. Longest
// component-prefix wins; equivalent duplicate rules collapse, conflicting rules
// fail. This deterministic precedence is an internal toolchain choice.
// Rules: rules/compiler/debug_information.md §§54(1)–(4),59(1)–(3).
func NewSourcePathMapper(mappings []SourcePathMapping) (SourcePathMapper, error) {
	unique := map[SourceLookupPath]SourceLookupPath{}
	for _, mapping := range mappings {
		from, err := normalizeLookupPath(mapping.From)
		if err != nil {
			return SourcePathMapper{}, fmt.Errorf("source mapping root: %w", err)
		}
		to, err := normalizeLookupPath(mapping.To)
		if err != nil {
			return SourcePathMapper{}, fmt.Errorf("source mapping destination: %w", err)
		}
		if previous, exists := unique[from]; exists && previous != to {
			return SourcePathMapper{}, fmt.Errorf("conflicting debug source mappings for %q", from)
		}
		unique[from] = to
	}
	var mapper SourcePathMapper
	for from, to := range unique {
		mapper.mappings = append(mapper.mappings, SourcePathMapping{From: from, To: to})
	}
	sort.Slice(mapper.mappings, func(i, j int) bool {
		left, right := mapper.mappings[i].From, mapper.mappings[j].From
		if len(left) != len(right) {
			return len(left) > len(right)
		}
		return left < right
	})
	return mapper, nil
}

// Mappings returns detached canonical policy records for inspection. No mutable
// policy supplied by a caller can alter a mapper already used by a snapshot.
// Rules: rules/compiler/debug_information.md §§54,59.
func (mapper SourcePathMapper) Mappings() []SourcePathMapping {
	return append([]SourcePathMapping(nil), mapper.mappings...)
}

// Map applies at most one rule to the original lookup path. It never cascades
// remappings, guesses a source root, folds filesystem case, or rewrites an
// unmatched path into a basename that could hide module/path collisions.
// Rules: rules/compiler/debug_information.md §§53(5),54,59.
func (mapper SourcePathMapper) Map(lookup SourceLookupPath) (SourceLookupPath, error) {
	normalized, err := normalizeLookupPath(lookup)
	if err != nil {
		return "", err
	}
	for _, mapping := range mapper.mappings {
		if suffix, match := lookupRootSuffix(string(normalized), string(mapping.From)); match {
			if suffix == "" {
				return mapping.To, nil
			}
			if mapping.To == "." {
				// Stripping a Unix root must not reinterpret a directory named
				// "C:" as an absolute Windows drive in the portable output.
				if len(suffix) >= 2 && suffix[1] == ':' {
					return "", fmt.Errorf("remapped relative debug lookup would be ambiguous with a drive path")
				}
				return SourceLookupPath(suffix), nil
			}
			return SourceLookupPath(strings.TrimSuffix(string(mapping.To), "/") + "/" + suffix), nil
		}
	}
	return normalized, nil
}

// LocatedSource keeps lookup presentation separate from immutable semantic file
// and compiled-content identities. Source ranges, types, specialization IDs and
// dependency keys continue to refer to canonical facts, never LookupPath.
// Rules: rules/compiler/debug_information.md §§53–55.
type LocatedSource struct {
	File       SourceFileIdentity
	Content    SourceContentIdentity
	LookupPath SourceLookupPath
}

// Locate consumes the lexer's exact compiled-content evidence and explicit
// producer-owned semantic identity; only its lookup path is remapped. Missing
// source evidence fails rather than inventing a filesystem/content identity.
// Rules: rules/compiler/debug_information.md §§53(3)–(5),54(2),55(1).
func (mapper SourcePathMapper) Locate(file SourceFileIdentity, source SourceContent) (LocatedSource, error) {
	if err := file.Validate(); err != nil {
		return LocatedSource{}, err
	}
	if !source.Identity.known {
		return LocatedSource{}, fmt.Errorf("debug lookup requires compiled source-content identity")
	}
	lookup, err := mapper.Map(SourceLookupPath(source.File))
	if err != nil {
		return LocatedSource{}, err
	}
	return LocatedSource{File: file, Content: source.Identity, LookupPath: lookup}, nil
}

// normalizeLookupPath accepts normalized portable paths and either native
// Windows separator spelling, without consulting the build host. Dot/parent
// traversal is rejected rather than resolved without symlink knowledge.
// Rules: rules/compiler/debug_information.md §§53(1),54,59(3).
func normalizeLookupPath(input SourceLookupPath) (SourceLookupPath, error) {
	p := strings.ReplaceAll(string(input), "\\", "/")
	if p == "" || strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("debug lookup path is empty or contains NUL")
	}
	if p == "." {
		return ".", nil
	}
	anchor, rest := "", p
	unc := false
	switch {
	case len(p) >= 2 && p[1] == ':':
		if len(p) < 3 || p[2] != '/' || !((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) {
			return "", fmt.Errorf("debug lookup path has an invalid or drive-relative prefix")
		}
		anchor, rest = p[:3], p[3:]
	case strings.HasPrefix(p, "//"):
		anchor, rest, unc = "//", p[2:], true
	case strings.HasPrefix(p, "/"):
		anchor, rest = "/", p[1:]
	}
	rest = strings.TrimSuffix(rest, "/")
	parts := strings.Split(rest, "/")
	if rest != "" {
		for _, part := range parts {
			if part == "" || part == "." || part == ".." {
				return "", fmt.Errorf("debug lookup path must have normalized components")
			}
		}
	}
	if unc && (rest == "" || len(parts) < 2) {
		return "", fmt.Errorf("debug UNC lookup requires server and share")
	}
	return SourceLookupPath(anchor + rest), nil
}

// lookupRootSuffix matches path components and address roots, never textual
// siblings such as /src-other or another drive/network root.
// Rules: rules/compiler/debug_information.md §§53–54.
func lookupRootSuffix(lookup, root string) (string, bool) {
	if lookup == root {
		return "", true
	}
	if root == "." {
		if strings.HasPrefix(lookup, "/") || (len(lookup) >= 2 && lookup[1] == ':') {
			return "", false
		}
		return lookup, true
	}
	if root == "/" && strings.HasPrefix(lookup, "//") {
		return "", false
	}
	prefix := strings.TrimSuffix(root, "/") + "/"
	if strings.HasPrefix(lookup, prefix) {
		return strings.TrimPrefix(lookup, prefix), true
	}
	return "", false
}
