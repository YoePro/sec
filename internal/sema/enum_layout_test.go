package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// Source enums retain exact resolved aliases, values and underlying widths;
// native-size enums and enclosing structs use the selected target's facts.
// Rules: rules/memory/layout.md — §§14,47; rules/declarations/enums.md — §14.1.
func TestSourceIntegerEnumLayouts(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/enum_layout.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "armv7"} {
		t.Run(arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(string(data), "enum_layout.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			r, err := definition.LayoutResolver()
			if err != nil {
				t.Fatal(err)
			}
			req := LayoutRequirementOf(a.types["Status"])
			status := r.Resolve(req)
			if !status.Complete() || status.SizeBytes.Int64() != int64(plan.PointerWidthBits/8) || len(status.Variants) != 3 || status.Variants[2].Tag.Int64() != 9 || status.ValidBitPattern != "closed enum values {-2,9}" {
				t.Fatalf("status %+v", status)
			}
			req.EnumMembers[0].Value.SetInt64(100)
			if a.types["Status"].EnumConsts["Low"].Value.Int64() != -2 {
				t.Fatal("requirement changed Sema enum")
			}
			wide := r.Resolve(LayoutRequirementOf(a.types["Wide"]))
			if !wide.Complete() || wide.SizeBytes.Int64() != 32 || !strings.Contains(wide.ValidBitPattern, "340282366920938463463374607431768211456") {
				t.Fatalf("wide %+v", wide)
			}
			holder := r.Resolve(LayoutRequirementOf(a.types["Holder"]))
			if !holder.Complete() || holder.Fields[1].Offset.Int64() != int64(plan.PointerWidthBits/8) {
				t.Fatalf("holder %+v", holder)
			}
			allocations := 0
			for _, operation := range a.arenaOperationPlans {
				if operation.Operation != ArenaOperationNew {
					continue
				}
				allocations++
				if operation.ElementLayout == nil || operation.ElementLayout.SizeBytes.Cmp(status.SizeBytes) != 0 || operation.ElementLayout.AlignBytes.Cmp(status.AlignBytes) != 0 {
					t.Fatalf("Arena did not consume the shared enum layout: %+v", operation)
				}
			}
			if allocations != 1 {
				t.Fatalf("got %d enum allocations", allocations)
			}
			// A bit-backed enum takes the smallest unsigned storage holding
			// its N bits and is open over 0 ..= 2^N - 1 (layout.md § 14(3a)).
			flag := r.Resolve(LayoutRequirementOf(a.types["Flag"]))
			if !flag.Complete() || flag.SizeBytes.Int64() != 1 || flag.OpenBitWidth != 3 {
				t.Fatalf("Flag layout: %+v", flag)
			}
			// A string-backed enum is the string descriptor with its closed
			// declared values (enums.md § 19; layout.md § 20(6)).
			text := r.Resolve(LayoutRequirementOf(a.types["Text"]))
			ptr := int64(plan.PointerWidthBits / 8)
			if !text.Complete() || text.SizeBytes.Int64() != 2*ptr || text.AlignBytes.Int64() != ptr || len(text.Variants) != 1 ||
				text.Variants[0].Tag != nil || text.ValidBitPattern != `string descriptor holding one of {"ready"}` {
				t.Fatalf("Text layout: %+v", text)
			}
		})
	}
}

// A source bit-backed enum resolves through layout.md § 14(3a): bit[2] in one
// byte, bit[12] in two, open over its complete domain, and a struct holding
// one places it at its carrier alignment on 32/64-bit plans. An enum over a
// contract-free named integer uses that integer's storage (§§ 14(1), 18).
// Rules: rules/memory/layout.md — § 14(3a); rules/declarations/enums.md — § 10.
func TestSourceBitEnumLayouts(t *testing.T) {
	source := `module main

enum Pin bit[2] {
    Off = 0,
    On = 1,
}

enum Code bit[12] {
    Zero = 0,
    Max = 4095,
}

type Unit8 uint8

enum Level: Unit8 {
    Low = 1,
    High = 200,
}

type Frame struct {
    flag: bool,
    code: Code,
    pin: Pin,
}
`
	for _, arch := range []string{"amd64", "armv7"} {
		t.Run(arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "bit_enum_layout.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			r, err := definition.LayoutResolver()
			if err != nil {
				t.Fatal(err)
			}
			pin := r.Resolve(LayoutRequirementOf(a.types["Pin"]))
			if !pin.Complete() || pin.SizeBytes.Int64() != 1 || pin.OpenBitWidth != 2 || len(pin.Variants) != 2 {
				t.Fatalf("pin %+v", pin)
			}
			code := r.Resolve(LayoutRequirementOf(a.types["Code"]))
			if !code.Complete() || code.SizeBytes.Int64() != 2 || code.AlignBytes.Int64() != 2 || code.Variants[1].Tag.Int64() != 4095 {
				t.Fatalf("code %+v", code)
			}
			level := r.Resolve(LayoutRequirementOf(a.types["Level"]))
			if !level.Complete() || level.SizeBytes.Int64() != 1 || level.ValidBitPattern != "closed enum values {1,200}" {
				t.Fatalf("level %+v", level)
			}
			frame := r.Resolve(LayoutRequirementOf(a.types["Frame"]))
			if !frame.Complete() || frame.Fields[1].Offset.Int64() != 2 || frame.Fields[2].Offset.Int64() != 4 || frame.SizeBytes.Int64() != 6 {
				t.Fatalf("frame %+v", frame)
			}
		})
	}
}
