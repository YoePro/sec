package linking

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// elfSymbols is what one relocatable object or image says about its symbols.
// Weak references are optional, so they never become requirements.
// Rules: rules/compiler/linking.md — §§ 18, 26–27.
type elfSymbols struct {
	// Defined maps a global or weak definition to whether it is weak.
	Defined map[string]bool
	// Local counts the named local functions and data objects; several inputs
	// may use the same local name.
	Local      map[string]int
	References map[string]bool
	Weak       map[string]bool
}

// verifyELFTarget rejects a file whose format, machine, width or byte order is
// not the environment's.
// Rules: rules/compiler/linking.md — §§ 4, 51, 66.
func verifyELFTarget(file *elf.File, environment LinkEnvironment, types ...elf.Type) error {
	if file.Machine != environment.Machine || file.Class != environment.Class || file.Data != environment.Order {
		return fmt.Errorf("it is %v %v %v, but %s requires %v %v %v", file.Machine, file.Class, file.Data, environment.Identity, environment.Machine, environment.Class, environment.Order)
	}
	for _, kind := range types {
		if file.Type == kind {
			return nil
		}
	}
	return fmt.Errorf("it is an ELF file of type %v, expected %v", file.Type, types)
}

// readELFSymbols reads the static symbol table of an ELF file.
// Rules: rules/compiler/linking.md — § 18.
func readELFSymbols(file *elf.File) (elfSymbols, error) {
	result := elfSymbols{Defined: map[string]bool{}, Local: map[string]int{}, References: map[string]bool{}, Weak: map[string]bool{}}
	symbols, err := file.Symbols()
	if errors.Is(err, elf.ErrNoSymbols) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	for _, symbol := range symbols {
		binding, kind := elf.ST_BIND(symbol.Info), elf.ST_TYPE(symbol.Info)
		if symbol.Name == "" || kind == elf.STT_SECTION || kind == elf.STT_FILE {
			continue
		}
		switch {
		case symbol.Section == elf.SHN_UNDEF && binding == elf.STB_WEAK:
			result.Weak[symbol.Name] = true
		case symbol.Section == elf.SHN_UNDEF:
			result.References[symbol.Name] = true
		case binding == elf.STB_LOCAL:
			result.Local[symbol.Name]++
		default:
			result.Defined[symbol.Name] = binding == elf.STB_WEAK
		}
	}
	return result, nil
}

// readSharedExports lists the symbols a shared library offers to a new link and
// its loader name. A hidden version is only for images linked long ago.
// Rules: rules/compiler/linking.md — §§ 20, 30, 33.
func readSharedExports(file *elf.File) (map[string]bool, string, error) {
	names, err := file.DynString(elf.DT_SONAME)
	if err != nil {
		return nil, "", err
	}
	loader := ""
	if len(names) != 0 {
		loader = names[0]
	}
	symbols, err := file.DynamicSymbols()
	if err != nil {
		return nil, "", err
	}
	exports := map[string]bool{}
	for _, symbol := range symbols {
		if symbol.Section != elf.SHN_UNDEF && elf.ST_BIND(symbol.Info) != elf.STB_LOCAL && !(symbol.HasVersion && symbol.VersionIndex.IsHidden()) {
			exports[symbol.Name] = true
		}
	}
	return exports, loader, nil
}

// readStaticArchive reads the members of a System V archive as link units.
// Every symbol is qualified by the archive's provider or, for a reference, by
// what qualify answers.
// Rules: rules/compiler/linking.md — §§ 26–27.
func readStaticArchive(data []byte, id StaticArchiveIdentity, environment LinkEnvironment, visit func(member string, symbols elfSymbols) error) error {
	const magic = "!<arch>\n"
	if !bytes.HasPrefix(data, []byte(magic)) {
		return fmt.Errorf("%s is not a static archive", id)
	}
	position := len(magic)
	for index := 0; position < len(data); index++ {
		if position+60 > len(data) || string(data[position+58:position+60]) != "`\n" {
			return fmt.Errorf("%s has a damaged member header", id)
		}
		name := strings.TrimSpace(string(data[position : position+16]))
		size, err := strconv.Atoi(strings.TrimSpace(string(data[position+48 : position+58])))
		position += 60
		if err != nil || size < 0 || position+size > len(data) {
			return fmt.Errorf("%s has a damaged member header", id)
		}
		content := data[position : position+size]
		position += size + size%2
		if !bytes.HasPrefix(content, []byte(elf.ELFMAG)) {
			continue // the symbol index and the long name table
		}
		file, err := elf.NewFile(bytes.NewReader(content))
		if err != nil {
			return fmt.Errorf("%s(%s): %w", id, name, err)
		}
		if err := verifyELFTarget(file, environment, elf.ET_REL); err != nil {
			return fmt.Errorf("%s(%s): %w", id, name, err)
		}
		symbols, err := readELFSymbols(file)
		if err != nil {
			return fmt.Errorf("%s(%s): %w", id, name, err)
		}
		if err := visit(fmt.Sprintf("%s#%d", name, index), symbols); err != nil {
			return err
		}
	}
	return nil
}

// fileDigest identifies the content of a link input.
// Rules: rules/compiler/linking.md — § 62.
func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// readELFReferences reads which function or data object each relocation belongs
// to and which symbol it names. Unwind tables describe code without using it.
// Rules: rules/compiler/linking.md — §§ 18, 40.
func readELFReferences(file *elf.File) ([]objectEdge, error) {
	symbols, err := file.Symbols()
	if errors.Is(err, elf.ErrNoSymbols) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	holders := map[elf.SectionIndex][]elf.Symbol{}
	for _, symbol := range symbols {
		if symbol.Size != 0 && symbol.Section != elf.SHN_UNDEF {
			holders[symbol.Section] = append(holders[symbol.Section], symbol)
		}
	}
	for _, inside := range holders {
		sort.SliceStable(inside, func(i, j int) bool { return inside[i].Value < inside[j].Value })
	}
	seen := map[objectEdge]bool{}
	var edges []objectEdge
	for _, section := range file.Sections {
		if section.Type != elf.SHT_RELA || int(section.Info) >= len(file.Sections) || file.Sections[section.Info].Name == ".eh_frame" {
			continue
		}
		data, err := section.Data()
		if err != nil {
			return nil, err
		}
		for ; len(data) >= 24; data = data[24:] {
			offset, info := file.ByteOrder.Uint64(data), file.ByteOrder.Uint64(data[8:])
			index := int(info >> 32)
			if index == 0 || index > len(symbols) || symbols[index-1].Name == "" || elf.ST_TYPE(symbols[index-1].Info) == elf.STT_SECTION {
				continue
			}
			edge := objectEdge{to: symbols[index-1].Name}
			inside := holders[elf.SectionIndex(section.Info)]
			if at := sort.Search(len(inside), func(i int) bool { return inside[i].Value > offset }) - 1; at >= 0 && offset < inside[at].Value+inside[at].Size {
				edge.from = inside[at].Name
			}
			if !seen[edge] {
				seen[edge] = true
				edges = append(edges, edge)
			}
		}
	}
	return edges, nil
}
