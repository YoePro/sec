package sema

import (
	"testing"

	"sec/internal/diagnostics"
)

func TestAllocationMetadataDefaultsToNoAllocation(t *testing.T) {
	input := `
module main

fn Identity(value: int) int {
    let copy := value
    return copy
}
`

	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, input)
	assertSemaErrors(t, errors, nil)

	functions := analyzer.functions["Identity"]
	if len(functions) != 1 {
		t.Fatalf("wrong function count. got=%d want=1", len(functions))
	}
	if functions[0].AllocationEffect != AllocationEffectNone {
		t.Fatalf("wrong allocation effect. got=%q want=%q", functions[0].AllocationEffect, AllocationEffectNone)
	}
	if analyzer.allocationContext.Available {
		t.Fatalf("allocation context should be unavailable until Arena support is implemented: %+v", analyzer.allocationContext)
	}
}

func TestSymbolStorageOrigins(t *testing.T) {
	input := `
module main

type Peripheral register[8] {
    Enabled: bit,
    _: bit[7],
}

impl Peripheral {
    fn Enable() void {
        self.Enabled = true
    }
}

let ordinary := 1

@address(PeripheralEndpoint)
let mut peripheral: Peripheral

hardware region RegisterSpace {
    domain: "cpu-physical",
    kind: HardwareRegionKind.MMIO,
    base: 0x40020000,
    size: 0x10000,
    readable: true,
    writable: true,
}
hardware resource PeripheralState { width: 8, }
hardware endpoint PeripheralEndpoint {
    kind: HardwareEndpointKind.MemoryMapped,
    region: RegisterSpace,
    resource: PeripheralState,
    offset: 0x1000,
    size: 1,
    alignment: 1,
    read_widths: [8],
    write_widths: [8],
    read_footprint: HardwareFootprintKind.Whole,
    write_footprint: HardwareFootprintKind.Whole,
    read_effect: HardwareReadEffect.NonDestructive,
    write_operation: HardwareWriteOperation.Replace,
    ordering: HardwareOrdering.Volatile,
    completion: HardwareCompletion.Issued,
    atomicity: HardwareAtomicity.Unspecified,
    context: HardwareAccessContext.Current,
    fault: HardwareFaultContract.Platform,
}
`

	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, input)
	assertSemaErrors(t, errors, nil)

	ordinary := analyzer.symbols.get("ordinary")
	if ordinary.Storage != StorageOriginStatic {
		t.Fatalf("ordinary module storage origin = %q, want %q", ordinary.Storage, StorageOriginStatic)
	}

	peripheral := analyzer.symbols.get("peripheral")
	if peripheral.Storage != StorageOriginUnknown {
		t.Fatalf("addressed register storage origin = %q, want %q", peripheral.Storage, StorageOriginUnknown)
	}
	if peripheral.AddressStability != AddressStabilityFixed {
		t.Fatalf("addressed register stability = %q, want %q", peripheral.AddressStability, AddressStabilityFixed)
	}
	if !peripheral.Addressed || !peripheral.Volatile {
		t.Fatalf("addressed register metadata missing: %+v", peripheral)
	}
	// MD-077 § 4(7): the binding denotes the software instance of its
	// register type.
	if peripheral.Type.Kind != HardwareInstanceType || len(peripheral.Type.TypeArgs) != 1 || peripheral.Type.TypeArgs[0].Name != "Peripheral" {
		t.Fatalf("addressed register binding type = %s, want HardwareInstance[Peripheral]", typeDisplayName(peripheral.Type))
	}
}

func TestCallGraphRecordsOrderedDirectArenaEffects(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Use(buffer: ref mut byte[]) void {
	let mut arena := Arena.FromBuffer(buffer)
	let one := arena.New[int]()
	discard one
	arena.Reset()
	let many := arena.Alloc[byte](4u)
	discard many
	arena.Release()
}
`)
	assertSemaErrors(t, errors, nil)

	graph := analyzer.CallGraph()
	useID := callGraphNodeIDByName(t, graph, "Use")
	summary := graph.ArenaSummary(useID)
	want := []ArenaEffectKind{
		ArenaEffectCreateBorrowed,
		ArenaEffectAllocate,
		ArenaEffectReset,
		ArenaEffectAllocate,
		ArenaEffectRelease,
	}
	if len(summary.DirectEffects) != len(want) {
		t.Fatalf("direct Arena effects = %+v, want %v", summary.DirectEffects, want)
	}
	for index, kind := range want {
		if summary.DirectEffects[index].Kind != kind {
			t.Fatalf("Arena effect %d = %q, want %q", index, summary.DirectEffects[index].Kind, kind)
		}
	}
	if !summary.MayAllocate || len(summary.AllocationPath) != 1 || summary.AllocationPath[0] != useID {
		t.Fatalf("Arena summary = %+v, want direct allocation path", summary)
	}
}

func TestCallGraphPropagatesArenaAllocationOnlyAcrossSynchronousCalls(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Allocate() void {
	let arena := Arena.WithCapacity(64u)
}

fn Forward() void {
	Allocate()
}

fn Worker() void {
	Allocate()
}

fn main() void {
	Forward()
	let worker := try spawn Worker() { Err(_) => { return } }
	detach worker
}
`)
	assertSemaErrors(t, errors, nil)

	graph := analyzer.CallGraph()
	allocateID := callGraphNodeIDByName(t, graph, "Allocate")
	forwardID := callGraphNodeIDByName(t, graph, "Forward")
	workerID := callGraphNodeIDByName(t, graph, "Worker")
	mainID := callGraphNodeIDByName(t, graph, "main")

	forward := graph.ArenaSummary(forwardID)
	if !forward.MayAllocate || len(forward.AllocationPath) != 2 || forward.AllocationPath[0] != forwardID || forward.AllocationPath[1] != allocateID {
		t.Fatalf("Forward Arena summary = %+v", forward)
	}
	worker := graph.ArenaSummary(workerID)
	if !worker.MayAllocate || len(worker.AllocationPath) != 2 || worker.AllocationPath[1] != allocateID {
		t.Fatalf("Worker Arena summary = %+v", worker)
	}
	mainSummary := graph.ArenaSummary(mainID)
	if !mainSummary.MayAllocate {
		t.Fatalf("main should inherit allocation through synchronous Forward: %+v", mainSummary)
	}
	if len(mainSummary.AllocationPath) != 3 || mainSummary.AllocationPath[1] != forwardID {
		t.Fatalf("main allocation path = %+v, want main -> Forward -> Allocate", mainSummary.AllocationPath)
	}
}

func TestCallGraphDoesNotPropagateSpawnedArenaAllocationToSpawner(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Worker() void {
	let arena := Arena.Growable(64u)
}

fn main() void {
	let worker := try spawn Worker() { Err(_) => { return } }
	detach worker
}
`)
	assertSemaErrors(t, errors, nil)

	graph := analyzer.CallGraph()
	workerID := callGraphNodeIDByName(t, graph, "Worker")
	mainID := callGraphNodeIDByName(t, graph, "main")
	if !graph.ArenaSummary(workerID).MayAllocate {
		t.Fatal("Worker must retain its direct Arena allocation effect")
	}
	if summary := graph.ArenaSummary(mainID); summary.MayAllocate || len(summary.AllocationPath) != 0 {
		t.Fatalf("spawned body allocation leaked into spawner summary: %+v", summary)
	}
}

// Arena.New[T] and Arena.Alloc[T] share the safe typed-allocation type
// requirements, and each violation is its own registered error family.
//
// Rules:
//   - rules/memory/arena.md — § 19(1)-(4) "Type requirements"
//   - rules/memory/arena.md — § 120(1) required error categories
func TestArenaTypedAllocationRequirementsUseDistinctDiagnostics(t *testing.T) {
	declarations := `module main
interface Drawable {
    fn Area() int
}
type Holder struct {
    target: ref int
}
`
	tests := []struct {
		name    string
		element string
		wantID  string
	}{
		{name: "sized defaultable trivial", element: "int"},
		{name: "fixed array", element: "int[4]"},
		{name: "interface is unsized", element: "Drawable", wantID: diagnostics.ArenaUnsizedAllocationType},
		{name: "void is unsized", element: "void", wantID: diagnostics.ArenaUnsizedAllocationType},
		{name: "reference field has no default", element: "Holder", wantID: diagnostics.ArenaAllocationMissingDefault},
		{name: "owning dynamic array needs destruction", element: "int[]", wantID: diagnostics.ArenaNonTrivialDestructionType},
	}
	for _, test := range tests {
		for _, call := range []string{"New[" + test.element + "]()", "Alloc[" + test.element + "](4u)"} {
			t.Run(test.name+"/"+call, func(t *testing.T) {
				errors := analyzeSourceRaw(t, declarations+`
fn Use(buffer: ref mut byte[]) Result[void, AllocationError] {
    let mut arena := Arena.FromBuffer(buffer)
    let value := try arena.`+call+`
    discard value
    return Ok()
}
`)
				if test.wantID == "" {
					if len(errors) != 0 {
						t.Fatalf("errors = %v, want none", errors)
					}
					return
				}
				if len(errors) != 1 || errors[0].ID != test.wantID || errors[0].Help == "" {
					t.Fatalf("errors = %+v, want exactly one %s with help", errors, test.wantID)
				}
			})
		}
	}
}

// A generic parameter keeps its layout, default, and destruction facts until
// instantiation, so the generic body is not rejected eagerly.
func TestArenaTypedAllocationDefersGenericParameters(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
fn Make[T](buffer: ref mut byte[]) Result[void, AllocationError] {
    let mut arena := Arena.FromBuffer(buffer)
    let value := try arena.New[T]()
    discard value
    return Ok()
}
`)
	for _, err := range errors {
		switch err.ID {
		case diagnostics.ArenaUnsizedAllocationType, diagnostics.ArenaAllocationMissingDefault, diagnostics.ArenaNonTrivialDestructionType:
			t.Fatalf("generic parameter rejected eagerly: %v", err)
		}
	}
}
