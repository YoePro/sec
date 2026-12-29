package abi_test

import (
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/platform/target"
)

func bitfieldType(base cType, width uint16) cType {
	base.bitfield, base.width = true, width
	return base
}

func unnamedBitfieldType(base cType, width uint16) cType {
	base = bitfieldType(base, width)
	base.unnamed = true
	return base
}

// randomBitfields is one to four members of which most are bitfields; the last
// one is named, because C gives a struct without named members no meaning.
func randomBitfields(seed *rand.Rand, bases []cType) []cType {
	var fields []cType
	for range seed.Intn(6) {
		base := bases[seed.Intn(len(bases))]
		width := uint16(1 + seed.Intn(int(base.requirement.WidthBits)))
		switch seed.Intn(8) {
		case 0:
			fields = append(fields, base)
		case 1:
			fields = append(fields, unnamedBitfieldType(base, 0))
		case 2:
			fields = append(fields, unnamedBitfieldType(base, width))
		default:
			fields = append(fields, bitfieldType(base, width))
		}
	}
	return append(fields, bitfieldType(bases[seed.Intn(len(bases))], uint16(1+seed.Intn(8))))
}

// clangTargets lists the triples whose compilers must all agree with a target.
func clangTargets(triple string) []string {
	if strings.Contains(triple, "windows") {
		arch := strings.SplitN(triple, "-", 2)[0]
		return []string{arch + "-pc-windows-msvc", arch + "-w64-windows-gnu"}
	}
	return []string{triple}
}

// TestBitfieldLayoutMatchesClang compares the size, the alignment and the first
// bit of every member of random C structs and unions with the record layouts
// clang reports for every registered C target. A layout the resolver refuses is
// counted, never guessed.
// Rules: rules/platform/ffi.md — §§ 20, 22, 49; rules/platform/abi.md — § 20.
func TestBitfieldLayoutMatchesClang(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not available")
	}
	bases := []cType{typeI8, typeU8, typeI16, typeU16, typeI32, typeU32, typeI64}
	for _, definition := range target.Definitions() {
		if _, err := definition.ScalarPlan(); err != nil {
			continue
		}
		t.Run(definition.LLVMTriple+"/"+definition.Profile, func(t *testing.T) {
			t.Parallel()
			fixture := fixtureFor(t, definition)
			seed := rand.New(rand.NewSource(20))
			var source strings.Builder
			expected, refused := map[string]string{}, 0
			for index := range 600 {
				name := fmt.Sprintf("B%d", index)
				value := structType(name, randomBitfields(seed, bases)...)
				switch index % 6 {
				case 0:
					value = unionType(name, randomBitfields(seed, bases)...)
				case 1, 2:
					pack := int64(1) << seed.Intn(4)
					value.requirement.Pack = big.NewInt(pack)
					value.declaration = fmt.Sprintf("#pragma pack(push,%d)\n%s#pragma pack(pop)\n", pack, value.declaration)
				case 3:
					// A flexible-array member has the stored form of no elements.
					fields := randomBitfields(seed, bases)
					value = structType(name, append(fields, arrayType(bases[seed.Intn(len(bases))], 0))...)
					value.declaration = strings.Replace(value.declaration, "[0]", "[]", 1)
				}
				resolved := fixture.resolver.Resolve(value.requirement)
				if resolved.Completeness == layout.LayoutUnsupported {
					refused++
					continue
				}
				if !resolved.Complete() {
					t.Fatalf("%s: %s %v", value.declaration, resolved.Completeness, resolved.Missing)
				}
				text := fmt.Sprintf("%s/%s", resolved.SizeBytes, resolved.AlignBytes)
				for _, field := range resolved.Fields {
					first := new(big.Int).Lsh(resolved.Fields[field.Index].Offset, 3)
					if bits := field.Bitfield; bits != nil {
						first.Lsh(resolved.Fields[bits.Storage].Offset, 3)
						first.Add(first, big.NewInt(int64(bits.FirstBit)))
					}
					text += fmt.Sprintf(" %s@%s", field.Name, first)
				}
				expected[name] = text
				source.WriteString(value.declaration)
				fmt.Fprintf(&source, "%s v%d;\n", value.c, index)
			}
			if refused > 200 {
				t.Errorf("%d of 600 layouts refused", refused)
			}
			path := filepath.Join(t.TempDir(), "bits.c")
			if err := os.WriteFile(path, []byte(source.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, triple := range clangTargets(definition.LLVMTriple) {
				output, err := exec.Command(clang, "--target="+triple, "-ffreestanding", "-w", "-fsyntax-only", "-Xclang", "-fdump-record-layouts-complete", path).CombinedOutput()
				if err != nil {
					t.Skipf("clang does not compile for %s: %s", triple, output)
				}
				actual := recordLayouts(string(output))
				failures := 0
				for name, want := range expected {
					if actual[name] != want && failures < 5 {
						failures++
						t.Errorf("%s %s: resolver %s, clang %s", triple, name, want, actual[name])
						at := strings.Index(source.String(), " "+name+" {")
						t.Logf("%s", source.String()[max(0, at-24):at+strings.Index(source.String()[at:], "\n")])
					}
				}
			}
		})
	}
}

// recordLayouts reads clang's record dump as "size/align member@bit ...".
func recordLayouts(output string) map[string]string {
	layouts := map[string]string{}
	name, members := "", ""
	for _, line := range strings.Split(output, "\n") {
		position, text, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		words := strings.Fields(text)
		position = strings.TrimSpace(position)
		size, align := 0, 0
		switch {
		case strings.HasPrefix(strings.TrimSpace(text), "[sizeof="):
			fmt.Sscanf(strings.TrimSpace(text), "[sizeof=%d, align=%d", &size, &align)
			layouts[name] = fmt.Sprintf("%d/%d%s", size, align, members)
		case len(words) == 2 && (words[0] == "struct" || words[0] == "union"):
			name, members = words[1], ""
		case len(words) > 1 && strings.HasPrefix(words[len(words)-1], "f"):
			offset, bits, _ := strings.Cut(position, ":")
			byteAt, bitAt := 0, 0
			fmt.Sscan(offset, &byteAt)
			fmt.Sscanf(bits, "%d-", &bitAt)
			members += fmt.Sprintf(" %s@%d", words[len(words)-1], byteAt*8+bitAt)
		}
	}
	return layouts
}
