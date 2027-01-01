package semantic

import (
	"slices"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

const interfaceViewSource = `module main
interface Root { fn Id() int }
interface Left implements Root { fn A() int }
interface Right implements Root { fn B() int }
interface Both implements Left, Right {
    mut fn C(by: int) int
    property Level: int { get
        set value }
}
type Small struct { n: int }
impl Small implements Both {
    fn Id() int { return 1 }
    fn A() int { return 2 }
    fn B() int { return 4 }
    fn C(by: int) int {
        self.n += by
        return self.n
    }
    property Level: int {
        get { return self.n }
        set value { self.n = value }
    }
}
fn root(value: ref Root) int { return value.Id() }
fn both(value: ref mut Both) int {
    value.Level = value.Level + 1
    return root(value) + value.C(2)
}
fn main() int {
    let mut small := Small { n: 1 }
    return both(ref mut small)
}
`

func interfaceViewModule(t *testing.T) *Module {
	t.Helper()
	parsed := parser.New(lexer.NewWithFile(interfaceViewSource, "views.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	analyzer.AssumeAllocationPolicy("hosted")
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"views.sec"}, MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// TestInterfaceTablesFollowTheRequirementOrder checks the slot order, the one
// slot of a requirement inherited twice, the separate accessors, the parent
// tables and the operations that form a view and reach a parent.
// Rules: rules/declarations/interfaces.md — § 7.2(2)–(4), (7);
// rules/compiler/semantic_ir.md — § 63(6)–(7).
func TestInterfaceTablesFollowTheRequirementOrder(t *testing.T) {
	module := interfaceViewModule(t)
	names := map[string]*InterfaceDefinition{}
	for _, definition := range module.Interfaces {
		typ, _ := module.Types.Lookup(definition.TypeID)
		names[typ.Name] = definition
	}
	var slots []string
	for _, slot := range names["Both"].Slots {
		slots = append(slots, string(slot.Kind)+" "+slot.Name)
	}
	if want := []string{"method Id", "method A", "method B", "method C", "getter Level", "setter Level", "method ToString"}; !slices.Equal(slots, want) {
		t.Fatalf("slots %v, want %v", slots, want)
	}
	if parents := names["Both"].Parents; !slices.Equal(parents, []TypeID{names["Left"].TypeID, names["Right"].TypeID}) {
		t.Fatalf("parents %v", parents)
	}
	// Small has one table per interface, and both paths reach one Root table.
	tables := map[TypeID]*InterfaceTable{}
	for _, table := range module.InterfaceTables {
		tables[table.Interface] = table
	}
	if len(module.InterfaceTables) != 4 || len(tables) != 4 {
		t.Fatalf("%d tables for %d interfaces", len(module.InterfaceTables), len(tables))
	}
	left, right := tables[names["Left"].TypeID], tables[names["Right"].TypeID]
	if left.Parents[0] != right.Parents[0] || left.Parents[0] != tables[names["Root"].TypeID].ID {
		t.Fatalf("diamond parents %v and %v", left.Parents, right.Parents)
	}
	kinds := map[OpKind]int{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				kinds[op.Kind]++
			}
		}
	}
	if kinds[OpInterfaceView] != 1 || kinds[OpInterfaceUpcast] != 1 {
		t.Fatalf("operations %v", kinds)
	}
	printed := Format(module)
	for _, want := range []string{"interface.view", "interface.upcast", "interface.call \"interface-slot:main::Both#"} {
		if !strings.Contains(printed, want) {
			t.Errorf("the printed module has no %q", want)
		}
	}
}

// TestInterfaceVerifierRejectsForeignFacts breaks one fact of a valid module at
// a time.
// Rules: rules/declarations/interfaces.md — § 7.2; rules/compiler/semantic_ir.md — § 63(6)–(7).
func TestInterfaceVerifierRejectsForeignFacts(t *testing.T) {
	operation := func(m *Module, kind OpKind) *Operation {
		for _, fn := range m.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if block.Operations[index].Kind == kind {
						return &block.Operations[index]
					}
				}
			}
		}
		t.Fatalf("no %s", kind)
		return nil
	}
	// The table with the most slots is the one of Both.
	full := func(m *Module) *InterfaceTable {
		return slices.MaxFunc(m.InterfaceTables, func(a, b *InterfaceTable) int { return len(a.Slots) - len(b.Slots) })
	}
	for name, test := range map[string]struct {
		change func(*Module)
		want   string
	}{
		"second table": {func(m *Module) {
			table := *full(m)
			table.ID = InterfaceTableID(len(m.InterfaceTables) + 1)
			m.InterfaceTables = append(m.InterfaceTables, &table)
		}, "repeats a conformance"},
		"text of another type": {func(m *Module) {
			m.function(full(m).Slots[len(full(m).Slots)-1]).InterfaceTextOf = m.InterfaceTables[0].Interface
		}, "the type it describes"},
		"missing slot":      {func(m *Module) { full(m).Slots = full(m).Slots[1:] }, "does not have the shape"},
		"undefined method":  {func(m *Module) { full(m).Slots[0] = "main::absent" }, "not a Sec method"},
		"another signature": {func(m *Module) { full(m).Slots[3] = full(m).Slots[0] }, "does not have the slot's signature"},
		"writer behind reader": {func(m *Module) {
			slots := full(m).Slots
			m.function(slots[0]).Parameters[hiddenParameterCount(m.function(slots[0]))].Value.Type = m.function(slots[3]).Parameters[hiddenParameterCount(m.function(slots[3]))].Value.Type
		}, "slot's authority"},
		"another parent":       {func(m *Module) { full(m).Parents[0] = full(m).Parents[1] }, "another conformance for parent"},
		"slot without shape":   {func(m *Module) { m.Interfaces[0].Slots = m.Interfaces[0].Slots[:0] }, "is the slot of no interface"},
		"view without a table": {func(m *Module) { operation(m, OpInterfaceView).InterfaceTable = 0 }, "names no dispatch table"},
		"view of another type": {func(m *Module) { operation(m, OpInterfaceView).InterfaceTable = full(m).Parents[0] }, "another conformance"},
		"upcast to nowhere":    {func(m *Module) { operation(m, OpInterfaceUpcast).InterfacePath = []int{7} }, "follows no parent"},
		"short upcast":         {func(m *Module) { operation(m, OpInterfaceUpcast).InterfacePath = []int{0} }, "does not lead to"},
		"unproven view":        {func(m *Module) { operation(m, OpInterfaceView).Reference.SourceBorrow = 0 }, "borrow"},
	} {
		t.Run(name, func(t *testing.T) {
			module := interfaceViewModule(t)
			test.change(module)
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

func (m *Module) function(id FunctionID) *Function {
	for _, fn := range m.Functions {
		if fn.ID == id {
			return fn
		}
	}
	return nil
}

// TestInterfaceSlotKeepsTheDeclaredGuarantees checks that a slot carries the
// requirement's own guarantees, @noBlock included, that a stronger
// implementation adds none, and that the verifier rejects facts and bodies that
// do not hold the contract (MD053-T48).
// Rules: rules/declarations/interfaces.md — §§ 6–7 Amendment MD-053;
// rules/compiler/semantic_ir.md — § 63(9).
func TestInterfaceSlotKeepsTheDeclaredGuarantees(t *testing.T) {
	build := func() *Module {
		module, err := analyzedModule(t, `module main
interface Meter {
    @noBlock
    @noAlloc
    @noPanic
    fn Value() int
    fn Plain() int
}
type Reading struct { value: int }
impl Reading implements Meter {
    fn Value() int { return self.value }
    fn Plain() int { return self.value }
}
type Loud struct { value: int }
impl Loud {
    fn Shout() int { panic "no" }
}
fn read(meter: ref Meter) int { return meter.Value() + meter.Plain() }
fn main() int {
    let reading := Reading { value: 1 }
    let loud := Loud { value: 1 }
    if reading.value == 2 { discard loud.Shout() }
    return read(ref reading)
}
`, 19)
		if err != nil {
			t.Fatal(err)
		}
		return module
	}
	slot := func(m *Module, name string) *Function {
		for _, fn := range m.Functions {
			if fn.InterfaceSlot != nil && fn.Name == "Meter."+name {
				return fn
			}
		}
		t.Fatalf("no slot %s", name)
		return nil
	}
	module := build()
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	if got := slot(module, "Value").InterfaceSlot.Guarantees; !slices.Equal(got, []sema.Guarantee{sema.GuaranteeNoAlloc, sema.GuaranteeNoPanic, sema.GuaranteeNoBlock}) {
		t.Errorf("declared guarantees %v", got)
	}
	if plain := slot(module, "Plain"); len(plain.InterfaceSlot.Guarantees) != 0 || plain.NoAlloc || plain.NoPanic {
		t.Errorf("an undeclared guarantee reached the slot: %+v", plain)
	}
	if printed := Format(module); !strings.Contains(printed, " declares=noAlloc,noPanic,noBlock ") {
		t.Errorf("the printed slot lacks its contract:\n%s", printed)
	}
	target := func(m *Module) *Function {
		return m.function(m.InterfaceTables[0].Slots[slot(m, "Value").InterfaceSlot.Slot])
	}
	for name, test := range map[string]struct {
		change func(*Module)
		want   string
	}{
		"dropped guarantee": {func(m *Module) {
			slot(m, "Value").InterfaceSlot.Guarantees = slot(m, "Value").InterfaceSlot.Guarantees[1:]
		}, "other effect facts"},
		"added guarantee": {func(m *Module) { slot(m, "Plain").NoPanic = true }, "other effect facts"},
		"reordered":       {func(m *Module) { slices.Reverse(slot(m, "Value").InterfaceSlot.Guarantees) }, "canonical guarantee set"},
		"text that calls": {func(m *Module) {
			text := m.function(m.InterfaceTables[0].Slots[2])
			text.Blocks[0].Operations = slices.Insert(text.Blocks[0].Operations, 0, Operation{Kind: OpDirectCall, Callee: target(m).ID})
		}, "calls no function"},
		"allocating target": {func(m *Module) { target(m).MayAllocate = string(sema.AllocationMayAllocate) }, "may allocate"},
		"panicking new body": {func(m *Module) {
			for _, fn := range m.Functions {
				if strings.Contains(string(fn.ID), "Shout") && len(fn.Blocks) != 0 {
					target(m).Blocks, target(m).Entry = fn.Blocks, fn.Entry
				}
			}
		}, "reaches panic"},
	} {
		t.Run(name, func(t *testing.T) {
			module := build()
			test.change(module)
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}
