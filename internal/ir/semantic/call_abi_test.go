package semantic

import (
	"encoding/json"
	"strings"
	"testing"

	"sec/internal/abi"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const callABISource = `module main

type Pair struct {
	a: int64,
	b: float64,
}

type Big struct {
	a: int64,
	b: int64,
	c: int64,
}

unsafe extern "C" fn labs(value: c::long) c::long

fn swap(pair: Pair, small: int8) Pair {
	if small > 1 {
		return Pair{ a: 1, b: pair.b }
	}
	return pair
}

fn note(value: int64) void {
	discard value
}

fn grow(big: Big) Big {
	defer {
		note(big.a)
	}
	return big
}

fn keep[A, B](first: A, second: B) A {
	discard second
	return first
}

fn main() int {
	let pair := swap(Pair{ a: 1, b: 2.0 }, 1)
	let big := grow(Big{ a: pair.a, b: 2, c: 3 })
	let half: float64 := 2.5
	let first := keep(big.a, half)
	let real := keep(half, first)
	let second := keep(first, real)
	if unsafe labs(-3) == 3 && second == 1 {
		return 0
	}
	return 1
}
`

func callABIModule(t *testing.T, arch string) *Module {
	t.Helper()
	return callABIModuleOf(t, callABISource, arch)
}

func callABIModuleOf(t *testing.T, source, arch string) *Module {
	t.Helper()
	parser := parser.New(lexer.NewWithFile(source, "call_abi.sec"))
	program := parser.ParseProgram()
	if errors := parser.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 24})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	return module
}

func callABISpec(t *testing.T, module *Module, prefix string) (CallABIRecord, abi.CallPlanSpec) {
	t.Helper()
	for _, record := range module.CallABIs {
		if strings.HasPrefix(string(record.Function), prefix) {
			spec, err := record.Plan.Spec()
			if err != nil || !record.Resolved {
				t.Fatalf("%s: %v %q", prefix, err, record.Missing)
			}
			return record, spec
		}
	}
	t.Fatalf("no call ABI record for %s", prefix)
	return CallABIRecord{}, abi.CallPlanSpec{}
}

// Every function has one physical contract beside its unchanged semantic
// signature, and every direct call names its callee's record.
// Rules: sec_semantic_ir_callable_abi_package25.md — §§ 1-8; package25 §§ 35, 38.
func TestCallABIRecordsFollowThePlan(t *testing.T) {
	for _, expected := range []struct {
		arch, swap string
		indirect   bool
	}{{"amd64", "sec/sysv-x86_64", true}, {"arm64", "sec/", true}, {"armv7", "sec/", true}} {
		t.Run(expected.arch, func(t *testing.T) {
			module := callABIModule(t, expected.arch)
			if len(module.CallABIs) != len(module.Functions) {
				t.Fatalf("%d records for %d functions", len(module.CallABIs), len(module.Functions))
			}
			_, swap := callABISpec(t, module, "main::swap(")
			if !strings.HasPrefix(swap.Model.Identity.Model, expected.swap) || len(swap.Parameters) != 2 || swap.Return == nil {
				t.Fatalf("swap: %+v", swap)
			}
			_, grow := callABISpec(t, module, "main::grow(")
			if (len(grow.Hidden) == 1 && grow.Hidden[0].Role == abi.ReturnStorageRole) != expected.indirect {
				t.Fatalf("grow hidden inputs: %+v", grow.Hidden)
			}
			foreign, labs := callABISpec(t, module, "main::labs(")
			if foreign.Convention != abi.ConventionC || strings.HasPrefix(labs.Model.Identity.Model, "sec/") {
				t.Fatalf("labs: %s %s", foreign.Convention, labs.Model.Identity.Model)
			}
			// The semantic signature is untouched.
			fn := functionNamed(t, module, "grow")
			if len(fn.Parameters) != 1 || fn.ReturnType != fn.Parameters[0].Value.Type {
				t.Fatal("the ABI table changed a semantic signature")
			}
		})
	}
}

// Every specialization is an ordinary native signature of its ordered
// concrete types: the type arguments are part of its identity, and two
// orders never share a contract.
// Rules: package25 §§ 22, 35; monomorphization.md — § 13.3.
func TestSpecializationsHaveOrderedPlans(t *testing.T) {
	module := callABIModule(t, "amd64")
	seen := map[string]string{}
	for _, record := range module.CallABIs {
		if !strings.Contains(string(record.Function), "keep") {
			continue
		}
		spec, err := record.Plan.Spec()
		if err != nil {
			t.Fatalf("%s: %v %s", record.Function, err, record.Missing)
		}
		if len(spec.Parameters) != 2 || spec.Variadic || spec.Instantiation == "" {
			t.Fatalf("%s: %+v", record.Function, spec)
		}
		var classes []string
		for _, parameter := range spec.Parameters {
			info, err := parameter.Info.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			classes = append(classes, string(info.Parts[0].Class))
		}
		seen[strings.Join(classes, ",")] = record.Fingerprint
	}
	integerFirst, floatFirst := seen["integer,floating"], seen["floating,integer"]
	if len(seen) != 2 || integerFirst == "" || integerFirst == floatFirst {
		t.Fatalf("specialization plans: %v", seen)
	}
}

// Rules: sec_semantic_ir_callable_abi_package25.md — § 9; package25 §§ 43, 53.
func TestCallABIVerifierRejectsInconsistentTables(t *testing.T) {
	record := func(module *Module, name string) *CallABIRecord {
		for index := range module.CallABIs {
			if strings.HasPrefix(string(module.CallABIs[index].Function), "main::"+name+"(") {
				return &module.CallABIs[index]
			}
		}
		t.Fatalf("no record %s", name)
		return nil
	}
	call := func(module *Module) *Operation {
		return firstOperation(t, functionNamed(t, module, "main"), OpDirectCall)
	}
	for _, test := range []struct {
		name, want string
		change     func(*Module)
	}{
		{"missing plan", "call ABI table has no plan", func(m *Module) { m.LayoutPlan, m.Layouts = nil, nil }},
		{"order", "out of order", func(m *Module) { m.CallABIs[0], m.CallABIs[1] = m.CallABIs[1], m.CallABIs[0] }},
		{"unowned record", "does not belong to exactly one function", func(m *Module) { m.CallABIs[0].Function = "main::missing()" }},
		{"dropped record", "", func(m *Module) {
			last := m.CallABIs[len(m.CallABIs)-1]
			m.CallABIs = m.CallABIs[:len(m.CallABIs)-1]
			for _, fn := range m.Functions {
				if fn.ID == last.Function {
					fn.CallABI = 0
				}
			}
		}},
		{"convention", "has convention", func(m *Module) { record(m, "swap").Convention = abi.ConventionC }},
		{"foreign plan on a native call", "", func(m *Module) { record(m, "swap").Plan = record(m, "labs").Plan }},
		{"another plan", "", func(m *Module) { record(m, "grow").Plan = record(m, "swap").Plan }},
		{"operand order", "", func(m *Module) { r := record(m, "swap"); r.Operands = []int{1, 0} }},
		{"stale fingerprint", "", func(m *Module) { record(m, "swap").Fingerprint = "abi1:0" }},
		{"call through another record", "through call ABI", func(m *Module) { call(m).CallABI = record(m, "main").ID }},
		{"call in a cleanup region", "through call ABI #0", func(m *Module) {
			for _, op := range functionNamed(t, m, "grow").Blocks[0].Operations {
				if op.Region != nil {
					_ = eachOperation(op.Region.Blocks, func(op *Operation) error { op.CallABI = 0; return nil })
				}
			}
		}},
		{"call without a record", "through call ABI #0", func(m *Module) { call(m).CallABI = 0 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			module := callABIModule(t, "amd64")
			test.change(module)
			if err := verifyCallABIs(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

// Separately built units must agree on each imported callable.
// Rules: rules/platform/abi.md — §§ 31, 35-37; package25 §§ 37, 46.
func TestCallABICompatibilityOfUnits(t *testing.T) {
	definer := callABIModule(t, "amd64")
	importer := func() *Module {
		module := callABIModule(t, "amd64")
		module.Identity = "other"
		for _, fn := range module.Functions {
			fn.Imported, fn.DefiningModule = true, definer.Identity
		}
		return module
	}
	if err := VerifyCallABICompatibility(importer(), definer); err != nil {
		t.Fatal(err)
	}
	changed := importer()
	var swap, grow int
	for index, record := range changed.CallABIs {
		if strings.HasPrefix(string(record.Function), "main::swap(") {
			swap = index
		}
		if strings.HasPrefix(string(record.Function), "main::grow(") {
			grow = index
		}
	}
	changed.CallABIs[swap].Plan = changed.CallABIs[grow].Plan
	if err := VerifyCallABICompatibility(changed, definer); err == nil || !strings.Contains(err.Error(), "main::swap(") {
		t.Fatalf("another contract was accepted: %v", err)
	}
	other := callABIModule(t, "arm64")
	other.Identity = definer.Identity
	if err := VerifyCallABICompatibility(importer(), other); err == nil {
		t.Fatal("a unit of another plan was accepted")
	}
	missing := importer()
	missing.CallABIs[swap].Resolved = false
	if err := VerifyCallABICompatibility(missing, definer); err == nil || !strings.Contains(err.Error(), "different ABI contracts") {
		t.Fatalf("an unresolved import of a resolved callable was accepted: %v", err)
	}
}

// Persisted Semantic IR keeps the plans; a changed plan is refused as stale.
// Rules: rules/platform/abi.md — §§ 33-37; package25 §§ 37, 50.
func TestCallABITableSurvivesSerialization(t *testing.T) {
	module := callABIModule(t, "amd64")
	data := mustSerialize(t, module)
	assertSerializationRoundTrip(t, module)
	if !json.Valid(data) || !strings.Contains(string(data), "abi1:") {
		t.Fatal("the serialized module has no ABI fingerprint")
	}
}

// Extra arguments of a C variadic call are promoted values of their own; equal
// calls share one contract, and the verifier rejects anything unpromoted,
// misattributed or hidden behind the declaration's contract.
// Rules: rules/platform/ffi.md — §§ 26–27; package25 — §§ 22, 38, 43.
func TestCVariadicCallsHaveTheirOwnContract(t *testing.T) {
	const source = `module main

unsafe extern "C" fn printf(format: RawPtr[c::char], ...) c::int

fn show(p: RawPtr[c::char], small: c::char, f: c::float) void {
	unsafe {
		discard printf(p)
		discard printf(p, small, f, p)
		discard printf(p, small, f, p)
		discard printf(p, f)
	}
}

fn main() int {
	return 0
}
`
	build := func() (*Module, []*Operation, []*Operation) {
		module := callABIModuleOf(t, source, "amd64")
		var calls, promotions []*Operation
		for _, fn := range module.Functions {
			_ = eachOperation(fn.Blocks, func(op *Operation) error {
				switch op.Kind {
				case OpForeignCall:
					calls = append(calls, op)
				case OpVarArgPromote:
					promotions = append(promotions, op)
				}
				return nil
			})
		}
		if len(calls) != 4 || len(promotions) != 5 {
			t.Fatalf("%d calls and %d promotions", len(calls), len(promotions))
		}
		return module, calls, promotions
	}
	module, calls, promotions := build()
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	if calls[1].CallABI != calls[2].CallABI || calls[0].CallABI == calls[1].CallABI || calls[3].CallABI == calls[1].CallABI {
		t.Fatalf("contracts = %d %d %d %d", calls[0].CallABI, calls[1].CallABI, calls[2].CallABI, calls[3].CallABI)
	}
	if promotions[0].Promotion != "signed-to-int" || promotions[0].VarArg != 1 || promotions[1].Promotion != "float-to-double" {
		t.Fatalf("promotions = %+v %+v", promotions[0], promotions[1])
	}
	record, _ := module.CallABIOf(calls[1].CallABI)
	spec, err := record.Plan.Spec()
	if err != nil || !spec.Variadic || len(spec.VarArgs) != 3 || spec.Stack.VariadicFloats == nil || *spec.Stack.VariadicFloats != 1 {
		t.Fatalf("plan = %+v, %v", spec, err)
	}
	for want, spoil := range map[string]func([]*Operation, []*Operation){
		"without the call ABI of its arguments":   func(calls, _ []*Operation) { calls[1].CallABI = calls[0].CallABI },
		"is not a promoted C value":               func(calls, promotions []*Operation) { calls[3].Operands[1] = promotions[4].Operands[0] },
		"invalid abi.vararg-promote":              func(_, promotions []*Operation) { promotions[0].Promotion = "guess" },
		"float-to-double cannot take \"c::char\"": func(_, promotions []*Operation) { promotions[0].Promotion = "float-to-double" },
		"call argument arity mismatch":            func(calls, _ []*Operation) { calls[1].Operands = nil },
		"another type for variadic argument 0": func(calls, _ []*Operation) {
			calls[1].Operands[1], calls[1].Operands[3] = calls[1].Operands[3], calls[1].Operands[1]
		},
		"C variadic but not unsafe extern \"C\"": nil,
	} {
		module, calls, promotions := build()
		if spoil != nil {
			spoil(calls, promotions)
		} else {
			module.Functions[0].Unsafe = false
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %q", err, want)
		}
	}
}

// A call through a C function pointer names a declaration without a symbol
// whose plan leaves the pointer out, and a callback names a private C function
// that only calls its callable; the verifier rejects any other shape.
// Rules: rules/platform/ffi.md — §§ 24–25; rules/platform/abi.md — §§ 22–23;
// package25 — §§ 19–21.
func TestCFunctionPointersHaveTheirContracts(t *testing.T) {
	const source = `module main

unsafe extern "C" fn install(handler: c::fn(c::int, c::double) c::int) void

fn Handle(value: c::int, scale: c::double) c::int {
	return value
}

fn Call(handler: c::fn(c::int, c::double) c::int) c::int {
	unsafe {
		if handler is null {
			return 0
		}
		install(c::callback(Handle))
		install(c::callback(Handle))
		return handler(1, 2.0) + handler(3, 4.0)
	}
}

fn main() int {
	return 0
}
`
	find := func(module *Module) (callee, bridge *Function, address *Operation) {
		for _, fn := range module.Functions {
			if fn.CPointerCallee {
				if callee != nil {
					t.Fatal("one signature has two callees")
				}
				callee = fn
			}
			if fn.CallbackOf != "" {
				if bridge != nil {
					t.Fatal("one callable has two bridges")
				}
				bridge = fn
			}
			_ = eachOperation(fn.Blocks, func(op *Operation) error {
				if op.Kind == OpCallbackAddress {
					address = op
				}
				return nil
			})
		}
		if callee == nil || bridge == nil || address == nil {
			t.Fatalf("callee %v, bridge %v, address %v", callee, bridge, address)
		}
		return callee, bridge, address
	}
	module := callABIModuleOf(t, source, "amd64")
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	assertSerializationRoundTrip(t, module)
	callee, bridge, address := find(module)
	for _, fn := range []*Function{callee, bridge} {
		record, _ := module.CallABIOf(fn.CallABI)
		spec, err := record.Plan.Spec()
		if err != nil || record.Convention != "C" || len(spec.Parameters) != 2 {
			t.Fatalf("%s: plan %+v, %v (%s)", fn.ID, spec, err, record.Missing)
		}
		if first := record.Operands[0]; fn == callee && first != 1 || fn == bridge && first != 0 {
			t.Fatalf("%s: operands = %v", fn.ID, record.Operands)
		}
	}
	if address.Callee != bridge.ID || bridge.Extern || bridge.LinkName != "" {
		t.Fatalf("bridge = %+v", bridge)
	}
	for want, spoil := range map[string]func(callee, bridge *Function, address *Operation){
		"declaration without a symbol":          func(callee, _ *Function, _ *Operation) { callee.LinkName = "handler" },
		"does not have the pointer's signature": func(callee, _ *Function, _ *Operation) { callee.CVariadic, callee.Unsafe = true, true },
		"only calls its callable and returns":   func(_, bridge *Function, _ *Operation) { bridge.Blocks[0].Operations[0].Callee = callee.ID },
		"names no callback bridge":              func(callee, _ *Function, address *Operation) { address.Callee = callee.ID },
	} {
		module := callABIModuleOf(t, source, "amd64")
		spoil(find(module))
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
