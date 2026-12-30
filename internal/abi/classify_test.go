package abi_test

import (
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/abi"
	"sec/internal/layout"
	"sec/internal/platform/target"
)

// cType is one value type spelled both as a layout requirement and in C.
type cType struct {
	requirement layout.LayoutRequirement
	c           string
	declaration string
	// bitfield makes the type a member `c name:width`, or `c :width`.
	bitfield, unnamed bool
	width             uint16
}

func scalarType(name string, kind layout.ScalarKind, bits uint16, c string) cType {
	return cType{requirement: layout.LayoutRequirement{TypeIdentity: name, Kind: layout.LayoutScalar, Scalar: kind, WidthBits: bits}, c: c}
}

var (
	typeI8     = scalarType("int8", layout.ScalarSigned, 8, "signed char")
	typeU8     = scalarType("uint8", layout.ScalarUnsigned, 8, "unsigned char")
	typeI16    = scalarType("int16", layout.ScalarSigned, 16, "short")
	typeU16    = scalarType("uint16", layout.ScalarUnsigned, 16, "unsigned short")
	typeI32    = scalarType("int32", layout.ScalarSigned, 32, "int")
	typeU32    = scalarType("uint32", layout.ScalarUnsigned, 32, "unsigned")
	typeI64    = scalarType("int64", layout.ScalarSigned, 64, "long long")
	typeI128   = scalarType("int128", layout.ScalarSigned, 128, "__int128")
	typeI256   = scalarType("int256", layout.ScalarSigned, 256, "")
	typeF32    = scalarType("float32", layout.ScalarFloat, 32, "float")
	typeF64    = scalarType("float64", layout.ScalarFloat, 64, "double")
	typeLD     = scalarType("c::long_double", layout.ScalarFloat, 128, "long double")
	typePtr    = cType{requirement: layout.LayoutRequirement{TypeIdentity: "RawPtr", Kind: layout.LayoutDescriptor, Descriptor: "rawptr"}, c: "void *"}
	typeString = cType{requirement: layout.LayoutRequirement{TypeIdentity: "string", Kind: layout.LayoutDescriptor, Descriptor: "string"}}
)

func structType(name string, fields ...cType) cType {
	requirement := layout.LayoutRequirement{TypeIdentity: name, Kind: layout.LayoutStruct}
	declaration, body := "", ""
	for index, field := range fields {
		requirement.Fields = append(requirement.Fields, layout.FieldRequirement{Name: fmt.Sprintf("f%d", index), Requirement: field.requirement})
		declaration += field.declaration
		if field.bitfield {
			last := &requirement.Fields[len(requirement.Fields)-1]
			if field.unnamed {
				requirement.Fields = requirement.Fields[:len(requirement.Fields)-1]
				requirement.UnnamedBitfields = append(requirement.UnnamedBitfields, layout.UnnamedBitfieldRequirement{Before: len(requirement.Fields), Width: field.width, Requirement: field.requirement})
				body += fmt.Sprintf("%s :%d; ", field.c, field.width)
				continue
			}
			last.Bitfield = &layout.BitfieldRequirement{Width: field.width}
			body += fmt.Sprintf("%s f%d:%d; ", field.c, index, field.width)
		} else if field.requirement.Kind == layout.LayoutArray {
			body += fmt.Sprintf("%s f%d[%s]; ", field.c, index, field.requirement.Count)
		} else {
			body += fmt.Sprintf("%s f%d; ", field.c, index)
		}
	}
	return cType{requirement: requirement, c: "struct " + name, declaration: declaration + fmt.Sprintf("struct %s { %s};\n", name, body)}
}

// packedType is a struct under #pragma pack. The source keeps one of equal
// lines, so the pragmas name the struct.
func packedType(name string, pack int64, fields ...cType) cType {
	value := structType(name, fields...)
	value.requirement.Pack = big.NewInt(pack)
	value.declaration = fmt.Sprintf("#pragma pack(push,%d) // %s\n%s#pragma pack(pop) // %s\n", pack, name, value.declaration, name)
	return value
}

// alignedType is a struct with its own minAlign, _Alignas-like in C.
func alignedType(name string, alignment int64, fields ...cType) cType {
	value := structType(name, fields...)
	value.requirement.MinAlign = big.NewInt(alignment)
	value.declaration = strings.Replace(value.declaration, "struct "+name+" {", fmt.Sprintf("struct __attribute__((aligned(%d))) %s {", alignment, name), 1)
	return value
}

// unionType is a C union of the same members a structType would hold.
func unionType(name string, members ...cType) cType {
	value := structType(name, members...)
	value.requirement.Overlapping, value.c = true, "union "+name
	value.declaration = strings.Replace(value.declaration, "struct "+name+" {", "union "+name+" {", 1)
	return value
}

func arrayType(element cType, count int64) cType {
	requirement := element.requirement
	return cType{requirement: layout.LayoutRequirement{TypeIdentity: fmt.Sprintf("%s[%d]", requirement.TypeIdentity, count), Kind: layout.LayoutArray, Element: &requirement, Count: big.NewInt(count)}, c: element.c, declaration: element.declaration}
}

type modelFixture struct {
	definition target.Definition
	resolver   *layout.Resolver
	model      *abi.Model
}

func fixtureFor(t testing.TB, definition target.Definition) modelFixture {
	t.Helper()
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	alignments, err := definition.ScalarAlignments()
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := layout.NewResolver(plan, alignments)
	if err != nil {
		t.Fatal(err)
	}
	model, err := abi.ResolveModel(plan, resolver)
	if err != nil {
		t.Fatalf("%s: %v", definition.LLVMTriple, err)
	}
	return modelFixture{definition, resolver, model}
}

func fixtureNamed(t testing.TB, name string) modelFixture {
	t.Helper()
	parsed, ok := target.Parse(name)
	if !ok {
		t.Fatalf("unknown target %s", name)
	}
	definition, ok := target.Find(parsed)
	if !ok {
		t.Fatalf("unregistered target %s", name)
	}
	return fixtureFor(t, definition)
}

func (f modelFixture) value(value cType) abi.ValueRequest {
	return abi.ValueRequest{TypeIdentity: value.requirement.TypeIdentity, Layout: f.resolver.Resolve(value.requirement).ID}
}

func (f modelFixture) plan(convention abi.ConventionFamily, result *cType, parameters ...cType) (abi.CallABIPlan, error) {
	request := abi.CallRequest{Callable: "main::f", Convention: convention}
	if result != nil {
		value := f.value(*result)
		request.Return = &value
	}
	for _, parameter := range parameters {
		request.Parameters = append(request.Parameters, f.value(parameter))
	}
	return f.model.BuildCallPlan(request)
}

// transport spells one planned value as normalized machine units: integers in
// words, floating parts by width.
func transport(info abi.ABIArgSpec, word uint64) string {
	switch info.Kind {
	case abi.Ignore:
		return ""
	case abi.Indirect:
		return "ptr"
	}
	var units []string
	for _, part := range info.Parts {
		switch part.Class {
		case abi.MemoryClass:
			return "byval"
		case abi.FloatingClass:
			units = append(units, fmt.Sprintf("f%d", part.WidthBits))
		default:
			for width := uint64(0); width < part.WidthBits; width += word * 8 {
				units = append(units, "w")
			}
		}
	}
	return strings.Join(units, " ")
}

var (
	floatVector = regexp.MustCompile(`<2 x float>`)
	arrayText   = regexp.MustCompile(`\[(\d+) x (\w+)\]`)
	tokenText   = regexp.MustCompile(`\b(i\d+|float|double|x86_fp80|fp128|ptr|void)\b`)
)

// clangTransport normalizes one LLVM IR parameter or result the same way.
func clangTransport(text string, word uint64) string {
	switch {
	case strings.Contains(text, "byval("):
		return "byval"
	case strings.Contains(text, "sret("):
		return "sret"
	}
	text = floatVector.ReplaceAllString(text, "double")
	text = arrayText.ReplaceAllStringFunc(text, func(match string) string {
		groups := arrayText.FindStringSubmatch(match)
		count := 0
		fmt.Sscan(groups[1], &count)
		return strings.Repeat(groups[2]+" ", count)
	})
	var units []string
	for _, token := range tokenText.FindAllString(text, -1) {
		switch token {
		case "float":
			units = append(units, "f32")
		case "double":
			units = append(units, "f64")
		case "x86_fp80":
			units = append(units, "f80")
		case "fp128":
			units = append(units, "f128")
		case "ptr":
			units = append(units, "w")
		case "void":
		default:
			bits := uint64(0)
			fmt.Sscan(token[1:], &bits)
			for width := uint64(0); width < bits; width += word * 8 {
				units = append(units, "w")
			}
		}
	}
	return strings.Join(units, " ")
}

func splitArguments(text string) []string {
	var out []string
	depth, start := 0, 0
	for index, r := range text {
		switch r {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, text[start:index])
				start = index + 1
			}
		}
	}
	if strings.TrimSpace(text[start:]) != "" {
		out = append(out, text[start:])
	}
	return out
}

var structText = regexp.MustCompile(`%(struct|union)\.\w+`)

// homogeneousMembers expands a struct clang keeps as one IR type.
func homogeneousMembers(t *testing.T, fixture modelFixture, test abiCase, name string) string {
	t.Helper()
	values := append([]cType(nil), test.parameters...)
	if test.result != nil {
		values = append(values, *test.result)
	}
	for _, value := range values {
		if value.requirement.TypeIdentity != name {
			continue
		}
		classification, err := fixture.model.ClassifyParameter(abi.ConventionC, "main::f", 0, fixture.value(value))
		if err != nil {
			t.Fatal(err)
		}
		info, err := classification.Info().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, part := range info.Parts {
			if part.Class != abi.FloatingClass {
				return "%struct." + name
			}
			text += map[uint64]string{32: "float ", 64: "double ", 80: "x86_fp80 ", 128: "fp128 "}[part.WidthBits]
		}
		return text
	}
	return "%struct." + name
}

// sameTransport compares one value. Two IR spellings of the same machine
// transport are equal: a scalar clang leaves whole for its backend to place on
// the stack, and a floating scalar in general registers.
func sameTransport(plan, clang string, value cType, model string) bool {
	if plan == clang || plan == "ptr" && clang == "w" {
		return true
	}
	kind := value.requirement.Kind
	floating := value.requirement.Scalar == layout.ScalarFloat
	switch {
	case plan == "ptr" && strings.HasPrefix(model, "wasm"):
		// WebAssembly has no argument stack: byval is the address of a copy.
		return clang == "byval"
	case plan == "byval" && kind == layout.LayoutScalar && floating:
		return clang == "f80"
	case clang == "f128" && (strings.HasPrefix(model, "wasm") || kind == layout.LayoutScalar):
		// The backend splits binary128 into words or passes its address.
		return strings.Trim(plan, "w ") == "" || plan == "ptr"
	case kind == layout.LayoutScalar && floating:
		return clang == fmt.Sprintf("f%d", value.requirement.WidthBits) && strings.Trim(plan, "w ") == ""
	case plan == "byval" && kind == layout.LayoutScalar:
		return clang == "w w"
	case plan == "byval" && strings.Contains(model, "x86_64"):
		return clang == "w"
	case strings.Contains(model, "x86_64") && kind == layout.LayoutStruct:
		// An eightbyte with one float and padding uses one floating register
		// whichever width names it.
		return strings.ReplaceAll(plan, "f32", "f64") == strings.ReplaceAll(clang, "f32", "f64")
	}
	return false
}

type abiCase struct {
	name       string
	result     *cType
	parameters []cType
}

func abiCases(longDouble bool) []abiCase {
	pointer := func(value cType) *cType { return &value }
	one := func(name string, value cType) abiCase {
		return abiCase{name: name, result: pointer(value), parameters: []cType{value}}
	}
	inner := structType("Inner", typeF32, typeF32)
	raised := alignedType("Raised", 16, typeI64)
	cases := []abiCase{
		one("i8", typeI8), one("u16", typeU16), one("i32", typeI32), one("u32", typeU32), one("i64", typeI64), one("f32", typeF32), one("f64", typeF64), one("ptr", typePtr),
		one("i128", typeI128),
		one("s1", structType("S1", typeU8)),
		one("s3", structType("S3", typeU8, typeU8, typeU8)),
		one("s4", structType("S4", typeI16, typeU16)),
		one("s8", structType("S8", typeI32, typeI32)),
		one("s12", structType("S12", typeI32, typeI32, typeI32)),
		one("s16", structType("S16", typeI64, typeI64)),
		one("s24", structType("S24", typeI64, typeI64, typeI64)),
		one("sf", structType("Sf", typeF32)),
		one("sff", structType("Sff", typeF32, typeF32)),
		one("sfff", structType("Sfff", typeF32, typeF32, typeF32)),
		one("sffff", structType("Sffff", typeF32, typeF32, typeF32, typeF32)),
		one("sf5", structType("Sf5", arrayType(typeF32, 5))),
		one("sd", structType("Sd", typeF64)),
		one("sdd", structType("Sdd", typeF64, typeF64)),
		one("sdddd", structType("Sdddd", arrayType(typeF64, 4))),
		one("sif", structType("Sif", typeI32, typeF32)),
		one("sfi", structType("Sfi", typeF32, typeI32)),
		one("sid", structType("Sid", typeI32, typeF64)),
		one("sdi", structType("Sdi", typeF64, typeI32)),
		one("nested", structType("Nested", inner, inner)),
		one("mixed", structType("Mixed", inner, typeI32)),
		one("sp", structType("Sp", typePtr, typeI32)),
		one("s128", structType("S128", typeI128)),
		one("large", structType("Large", arrayType(typeI32, 40))),
		// The Arm conventions place a value by its members, so only a member
		// with a raised alignment starts at an even register.
		one("raised", raised),
		one("raised words", alignedType("RaisedWords", 16, typeI32, typeI32, typeI32)),
		one("raised floats", alignedType("RaisedFloats", 16, typeF64, typeF64)),
		one("raised member", structType("RaisedMember", raised)),
		one("raised past registers", alignedType("RaisedWide", 32, typeI32)),
		one("union one float", unionType("UnionF", typeF32)),
		one("union int double", unionType("UnionID", typeI32, typeF64)),
		one("union floats", unionType("UnionFF", typeF32, structType("UnionPair", typeF32, typeF32))),
		one("union homogeneous", unionType("UnionH", arrayType(typeF64, 4), typeF64, structType("UnionDD", typeF64, typeF64))),
		one("union bytes", unionType("UnionB", arrayType(typeU8, 5), typeI16)),
		one("union in struct", structType("Holder", typeF32, unionType("UnionHeld", typeF32, typeF32))),
		one("union after int", structType("Tagged", typeI32, unionType("UnionTagged", typeI32, typeF64))),
		one("large union", unionType("UnionLarge", arrayType(typeI32, 40), typeF64)),
		one("bitfield", structType("BitOne", bitfieldType(typeU32, 3))),
		one("bitfields", structType("BitThree", bitfieldType(typeU32, 1), bitfieldType(typeU32, 3), bitfieldType(typeU32, 28))),
		one("bitfield and float", structType("BitFloat", typeF64, bitfieldType(typeI32, 5))),
		one("floats around an unnamed bitfield", structType("BitGap", typeF32, unnamedBitfieldType(typeI32, 0), typeF32)),
		one("floats around unnamed bits", structType("BitUnnamed", typeF32, unnamedBitfieldType(typeI32, 3), typeF32)),
		one("bitfield then float", structType("BitFirst", bitfieldType(typeI64, 20), typeF32)),
		one("float and part of a long", structType("BitLong", typeF32, bitfieldType(typeI64, 3))),
		one("float and two bitfields", structType("BitPair", typeF32, bitfieldType(typeI32, 3), bitfieldType(typeI32, 3))),
		one("float and unnamed bits", structType("BitPadding", typeF32, unnamedBitfieldType(typeI32, 5))),
		one("float after zero width", structType("BitZeroFirst", unnamedBitfieldType(typeI32, 0), typeF32, bitfieldType(typeI32, 3))),
		one("float before zero width", structType("BitZeroLast", typeF64, bitfieldType(typeI32, 3), unnamedBitfieldType(typeI32, 0))),
		one("zero width in a member", structType("BitZeroInner", structType("BitZeroHeld", unnamedBitfieldType(typeI32, 0), typeF32), typeI32)),
		one("float and nested bitfield", structType("BitHeldFloat", structType("BitHeld", bitfieldType(typeU16, 9)), typeF32)),
		one("float and pointer bits", structType("BitPointer", typeF32, typePtr, bitfieldType(typeI32, 3))),
		one("packed float", packedType("PackedFloat", 1, typeI8, typeF32)),
		one("packed double", packedType("PackedDouble", 2, typeI16, typeF64)),
		one("packed floats", packedType("PackedFloats", 1, typeF32, typeF64)),
		one("bitfield union", unionType("BitUnion", bitfieldType(typeU32, 3))),
		one("bitfield union member", unionType("BitUnionTwo", bitfieldType(typeU16, 9), typeI8)),
		one("nested bitfield", structType("BitNested", structType("BitInner", bitfieldType(typeI64, 40)))),
	}
	if longDouble {
		pair := structType("LongPair", typeLD, typeLD)
		cases = append(cases,
			one("long double", typeLD),
			one("long double struct", structType("LongOne", typeLD)),
			one("long double nested", structType("LongNested", structType("LongInner", arrayType(typeLD, 1)))),
			one("long double pair", pair),
			one("long double four", structType("LongFour", arrayType(typeLD, 4))),
			one("long double five", structType("LongFive", arrayType(typeLD, 5))),
			one("long double after int", structType("LongTagged", typeI32, typeLD)),
			one("long double before double", structType("LongMixed", typeLD, typeF64)),
			one("long double union", unionType("LongUnion", typeLD, typeI64)),
			one("long double and double union", unionType("LongUnionD", typeLD, typeF64)),
			one("long double and words union", unionType("LongUnionW", typeLD, arrayType(typeI64, 2))),
			one("long double, double and int union", unionType("LongUnionT", typeLD, typeF64, typeI64)),
			one("long double, int and double union", unionType("LongUnionO", typeI64, typeF64, typeLD)),
			one("long double and struct union", unionType("LongUnionS", typeLD, structType("LongHeld", typeF32, typeI32, typeI64))),
			one("long double equal union", unionType("LongUnionL", typeLD, typeLD)),
			abiCase{name: "long double pressure", result: pointer(typeLD), parameters: []cType{typeI32, typeLD, typeF64, typeLD, typeI64, pair, typeLD, typeLD, typeLD, typeLD, typeLD, typeLD, typeF64, typeI32}},
		)
	}
	words := structType("Words", typeI64, typeI64)
	mixed := structType("Pair", typeI64, typeF64)
	floats := structType("Floats", typeF64, typeF64)
	repeat := func(value cType, count int) []cType {
		var out []cType
		for range count {
			out = append(out, value)
		}
		return out
	}
	cases = append(cases,
		abiCase{name: "integer pressure", parameters: append(repeat(typeI64, 5), words, typeI64, words)},
		abiCase{name: "mixed pressure", parameters: append(repeat(typeI64, 6), mixed, typeF64, typeI32)},
		abiCase{name: "float pressure", parameters: append(repeat(typeF64, 7), floats, typeF64, mixed, typeF32)},
		abiCase{name: "result storage pressure", result: pointer(structType("Big", typeI64, typeI64, typeI64)), parameters: append(repeat(typeI64, 4), words, typeI32)},
		abiCase{name: "wide pressure", parameters: []cType{typeI32, typeI128, typeI32, typeI128, typeI64, typeI128}},
	)
	return cases
}

// TestCTransportMatchesClang compares every registered C model with the IR
// clang emits for the same declarations on that target: argument transport,
// hidden result storage and reclassification after register exhaustion.
// Rules: rules/platform/abi.md — §§8–15,20,25; package25 §§51,59,61.
func TestCTransportMatchesClang(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not available")
	}
	for _, definition := range target.Definitions() {
		if _, err := definition.ScalarPlan(); err != nil {
			continue
		}
		t.Run(definition.LLVMTriple+"/"+definition.Profile, func(t *testing.T) {
			t.Parallel()
			fixture := fixtureFor(t, definition)
			plan, _ := definition.ScalarPlan()
			word := uint64(plan.PointerWidthBits / 8)
			cases := abiCases(plan.CABI.LongDoubleStorage == 128)
			seed := rand.New(rand.NewSource(25))
			scalars := []cType{typeI8, typeI16, typeI32, typeI64, typeF32, typeF64, typePtr}
			if plan.CABI.LongDoubleStorage == 128 {
				scalars = append(scalars, typeLD)
			}
			for index := range 200 {
				var values []cType
				for argument := range 1 + seed.Intn(6) {
					var fields []cType
					if index >= 150 {
						fields = randomBitfields(seed, scalars[:4])
					}
					for range 1 + seed.Intn(4) {
						field := scalars[seed.Intn(len(scalars))]
						if seed.Intn(5) == 0 {
							field = arrayType(field, int64(1+seed.Intn(3)))
						}
						fields = append(fields, field)
					}
					name := fmt.Sprintf("R%d_%d", index, argument)
					switch seed.Intn(4) {
					case 0:
						values = append(values, unionType(name, fields...))
					case 1:
						held := unionType(name+"_u", fields...)
						values = append(values, structType(name, scalars[seed.Intn(len(scalars))], held))
					default:
						values = append(values, structType(name, fields...))
					}
					if fixture.resolver.Resolve(values[len(values)-1].requirement).Completeness == layout.LayoutUnsupported {
						values = append(values[:len(values)-1], typeI32) // C compilers disagree about it.
					}
				}
				cases = append(cases, abiCase{name: fmt.Sprintf("random %d", index), result: &values[0], parameters: values})
			}
			var source strings.Builder
			declared := map[string]bool{}
			emit := func(value cType) {
				for _, line := range strings.SplitAfter(value.declaration, "\n") {
					if line != "" && !declared[line] {
						declared[line] = true
						source.WriteString(line)
					}
				}
			}
			plans := map[int]abi.CallABIPlan{}
			for index, test := range cases {
				planned, err := fixture.plan(abi.ConventionC, test.result, test.parameters...)
				if err != nil {
					var unsupported *abi.UnsupportedTransportError
					if errors.As(err, &unsupported) && strings.Contains(err.Error(), "128-bit") {
						continue
					}
					t.Fatalf("%s: %v", test.name, err)
				}
				plans[index] = planned
				result := "void"
				if test.result != nil {
					emit(*test.result)
					result = test.result.c
				}
				var parameters []string
				for position, parameter := range test.parameters {
					emit(parameter)
					parameters = append(parameters, fmt.Sprintf("%s p%d", parameter.c, position))
				}
				fmt.Fprintf(&source, "%s f%d(%s) { for (;;); }\n", result, index, strings.Join(parameters, ", "))
			}
			path := filepath.Join(t.TempDir(), "abi.c")
			if err := os.WriteFile(path, []byte(source.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			triple := definition.LLVMTriple
			command := exec.Command(clang, "--target="+triple, "-ffreestanding", "-w", "-O0", "-S", "-emit-llvm", "-o", "-", path)
			switch plan.CABI.Name {
			case "riscv-lp64d":
				command.Args = append(command.Args, "-mabi=lp64d", "-march=rv64gc")
			case "riscv-ilp32":
				command.Args = append(command.Args, "-mabi=ilp32", "-march=rv32imac")
			}
			output, err := command.CombinedOutput()
			if err != nil {
				t.Skipf("clang does not compile for %s: %s", triple, output)
			}
			functions := map[int]string{}
			definitionLine := regexp.MustCompile(`(?m)^define (.*?)@f(\d+)\((.*)\)[^)]*\{$`)
			arguments := map[int]string{}
			for _, match := range definitionLine.FindAllStringSubmatch(string(output), -1) {
				index := 0
				fmt.Sscan(match[2], &index)
				functions[index], arguments[index] = match[1], match[3]
			}
			for index, planned := range plans {
				spec, err := planned.Spec()
				if err != nil {
					t.Fatal(err)
				}
				expected := splitArguments(arguments[index])
				clangSide := func(text string) string {
					text = structText.ReplaceAllStringFunc(text, func(name string) string {
						return homogeneousMembers(t, fixture, cases[index], name[strings.Index(name, ".")+1:])
					})
					return clangTransport(text, word)
				}
				mismatch := func(position, left, right string) {
					t.Errorf("%s f%d (%s) %s: plan %q, clang %q", triple, index, cases[index].name, position, left, right)
				}
				if spec.Return != nil {
					info, _ := spec.Return.Info.Snapshot()
					if info.Kind == abi.Indirect {
						if plan.CABI.Name[:4] == "wasm" && strings.Contains(functions[index], "i128") ||
							plan.CABI.Name != "aapcs64" && strings.Contains(functions[index], "fp128") {
							// The backend turns a 128-bit result into storage.
						} else if len(expected) == 0 || clangSide(expected[0]) != "sret" {
							mismatch("result", "sret", arguments[index])
							continue
						} else {
							expected = expected[1:]
						}
					} else if left, right := transport(info, word), clangSide(functions[index]); !sameTransport(left, right, *cases[index].result, plan.CABI.Name) {
						mismatch("result", left, right)
					}
				}
				var got []string
				var types []cType
				for position, parameter := range spec.Parameters {
					info, _ := parameter.Info.Snapshot()
					if text := transport(info, word); text != "" {
						got, types = append(got, text), append(types, cases[index].parameters[position])
					}
				}
				var want []string
				for _, argument := range expected {
					want = append(want, clangSide(argument))
				}
				// clang spells the parts of one value as separate arguments on
				// some targets, so words are matched value by value.
				for position, left := range got {
					count := 1
					for count < len(want) && !sameTransport(left, strings.Join(want[:count], " "), types[position], plan.CABI.Name) {
						count++
					}
					if len(want) == 0 || !sameTransport(left, strings.Join(want[:count], " "), types[position], plan.CABI.Name) {
						mismatch(fmt.Sprintf("argument %d", position), left, strings.Join(want, ", "))
						want = nil
						break
					}
					want = want[count:]
				}
				if len(want) != 0 {
					mismatch("arguments", "none left", strings.Join(want, ", "))
				}
			}
		})
	}
}
