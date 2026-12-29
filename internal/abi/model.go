package abi

import (
	"fmt"
	"sort"

	"sec/internal/layout"
)

// ABISchema names the record shapes, classification rules and canonical
// encoding of this package. A change to any of them changes the identity, so
// an artifact of another schema can never match by accident.
// Rules: rules/platform/abi.md — §§5,36; rules/mlir/packages/sec-mlir-dialect_package25.md — §§32,36.
const ABISchema = "sec-abi-1"

// NativeCompilerABIVersion is the ABI-relevant compiler generation of the
// native Sec convention. It changes only when native transport changes.
// Rules: rules/platform/abi.md — §§5,37.
const NativeCompilerABIVersion = "1"

// algorithm is the classification family of one physical model.
type algorithm string

const (
	algorithmSysV    algorithm = "sysv-eightbyte"
	algorithmWin64   algorithm = "win64-slot"
	algorithmAAPCS64 algorithm = "aapcs64"
	algorithmAAPCS32 algorithm = "aapcs32"
	algorithmRISCV   algorithm = "riscv"
	algorithmWasm    algorithm = "wasm-basic"
)

// physicalModel is the immutable transport description of one registered C
// binary interface: argument and return resources, stack rules and its
// classification algorithm. Resource numbers are abstract indexes, never
// machine register names.
// Rules: rules/platform/abi.md — §§3,10,15,25–26; package25 §§6,12,23–24.
type physicalModel struct {
	name      string
	algorithm algorithm
	// word is the general register width and the outgoing stack slot, in bytes.
	word uint64
	// integers and floats are the argument registers of each class; floats is
	// zero where floating values travel in integer registers. AAPCS32 VFP
	// floats counts 32-bit units, which binary64 values take in pairs.
	integers, floats uint32
	// returnIntegers and returnFloats bound a directly returned value.
	returnIntegers, returnFloats uint32
	// stackAlignment is the outgoing stack alignment at a call, homeBytes the
	// caller-reserved home area before the first stack argument.
	stackAlignment, homeBytes uint64
	// resultInteger reports that hidden return storage takes the first integer
	// argument register; otherwise the model has a dedicated resource.
	resultInteger bool
	// sharedSlots: integer and floating registers share one position counter.
	sharedSlots bool
	// evenPairs: a value aligned to two words starts at an even register.
	evenPairs bool
	// naturalStack packs scalar stack arguments at their own size.
	naturalStack bool
	// callerExtends: the caller extends integers narrower than 32 bits.
	callerExtends bool
	// wordExtends additionally sign-extends 32-bit integers to the word.
	wordExtends bool
	// variadicStack: every foreign variadic argument is a stack argument.
	variadicStack bool
	// variadicIntegers: variadic floating values travel as integers.
	variadicIntegers bool
	// variadicFloats: the caller reports how many floating registers a
	// variadic call uses.
	variadicFloats bool
	// foreignInt128 admits the C __int128 extension type (MD-023).
	foreignInt128 bool
	// loneX87Upper keeps the original System V rule on Darwin: the upper part
	// of a `long double` whose lower part a C union makes an integer travels in
	// a floating register instead of putting the union in memory.
	loneX87Upper bool
}

// physicalModels registers the transport model of every C data model a target
// may select. A C model without an entry has no callable ABI and is rejected.
// Rules: rules/platform/abi.md — §3; package25 §6.
var physicalModels = map[string]physicalModel{}

func init() {
	register := func(c layout.CABIModel, model physicalModel) {
		model.name, model.word = c.Name, uint64(c.PointerWidthBits/8)
		physicalModels[c.Name] = model
	}
	sysv := physicalModel{algorithm: algorithmSysV, integers: 6, floats: 8, returnIntegers: 2, returnFloats: 2, stackAlignment: 16, resultInteger: true, callerExtends: true, variadicFloats: true, foreignInt128: true}
	register(layout.CModelSysVX8664, sysv)
	darwinX64 := sysv
	darwinX64.loneX87Upper = true
	register(layout.CModelDarwinX8664, darwinX64)
	register(layout.CModelWindowsX64, physicalModel{algorithm: algorithmWin64, integers: 4, floats: 4, returnIntegers: 1, returnFloats: 1, stackAlignment: 16, homeBytes: 32, resultInteger: true, sharedSlots: true})
	aapcs64 := physicalModel{algorithm: algorithmAAPCS64, integers: 8, floats: 8, returnIntegers: 2, returnFloats: 4, stackAlignment: 16, evenPairs: true, foreignInt128: true}
	register(layout.CModelAAPCS64, aapcs64)
	windows := aapcs64
	windows.variadicIntegers, windows.foreignInt128 = true, false
	register(layout.CModelWindowsARM64, windows)
	darwin := aapcs64
	darwin.evenPairs, darwin.naturalStack, darwin.callerExtends, darwin.variadicStack = false, true, true, true
	register(layout.CModelDarwinARM64, darwin)
	hard := physicalModel{algorithm: algorithmAAPCS32, integers: 4, floats: 16, returnIntegers: 1, returnFloats: 8, stackAlignment: 8, resultInteger: true, evenPairs: true, callerExtends: true, variadicIntegers: true}
	register(layout.CModelAAPCSLinuxHF, hard)
	register(layout.CModelAAPCSFreeBSDHF, hard)
	soft := hard
	soft.floats, soft.returnFloats = 0, 0
	register(layout.CModelAAPCSBareMetal, soft)
	riscv := physicalModel{algorithm: algorithmRISCV, integers: 8, returnIntegers: 2, stackAlignment: 16, resultInteger: true, callerExtends: true, variadicIntegers: true}
	register(layout.CModelRISCVILP32, riscv)
	double := riscv
	double.floats, double.returnFloats, double.wordExtends, double.foreignInt128 = 8, 2, true, true
	register(layout.CModelRISCVLP64D, double)
	wasm := physicalModel{algorithm: algorithmWasm, stackAlignment: 16, returnIntegers: 1, returnFloats: 1, callerExtends: true, foreignInt128: true}
	register(layout.CModelWasm32, wasm)
	register(layout.CModelWasm64, wasm)
}

// RegisteredCModels lists the C data models with a callable transport model.
// Rules: rules/platform/abi.md — §3.
func RegisteredCModels() []string {
	names := make([]string, 0, len(physicalModels))
	for name := range physicalModels {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ModelRef identifies one resolved callable model: its family and physical
// identity, the ABI schema and the exact plan it was resolved for.
// Rules: package25 §§6,32; rules/platform/abi.md — §§3,35.
type ModelRef struct {
	Identity ConventionIdentity
	// Physical names the registered transport model the family uses.
	Physical string
	Revision string
	PlanKey  string
}

// Key is the canonical, unambiguous spelling of the reference.
// Rules: package25 §32; rules/platform/abi.md — §§35–36.
func (ref ModelRef) Key() (string, error) {
	identity, err := ref.Identity.CanonicalKey()
	if err != nil {
		return "", err
	}
	return canonicalJSON([]string{identity, ref.Physical, ref.Revision, ref.PlanKey})
}

// Model is the one resolved ABI authority of a CompilationPlan: the three
// source families, the physical model behind each and the layouts of that same
// plan. It is read-only after resolution.
// Rules: rules/platform/abi.md — §§3–4,6; package25 §§6–7.
type Model struct {
	conventions ResolvedConventions
	physical    physicalModel
	layouts     *layout.Resolver
	plan        layout.CompilationPlanLayoutKey
	// cache is an optional accelerator; a nil cache classifies every time.
	cache *ClassificationCache
}

// UnresolvedModelError reports a plan without a registered callable ABI. The
// compiler host and the target triple are never consulted for a substitute.
// Rules: rules/platform/abi.md — §3; package25 §6.
type UnresolvedModelError struct{ OS, Arch, Triple, CModel string }

func (failure *UnresolvedModelError) Error() string {
	model := failure.CModel
	if model == "" {
		model = "none"
	}
	return fmt.Sprintf("target %s-%s (%s) has no callable ABI model for its C ABI %s; register the model in the platform definition", failure.OS, failure.Arch, failure.Triple, model)
}

// ResolveModel resolves the ABI authority of the plan a layout resolver is
// bound to. Every registered platform's system interface is its C interface,
// which is recorded as an explicit equivalence and never as a shared identity.
// Rules: rules/platform/abi.md — §§3–5; package25 §§6–7,43.
func ResolveModel(plan layout.ResolvedScalarPlan, layouts *layout.Resolver) (*Model, error) {
	if layouts == nil {
		return nil, fmt.Errorf("ABI model resolution requires the plan's layout resolver")
	}
	key := layouts.Key()
	expected, err := layout.LayoutKeyOf(plan, nil)
	if err != nil {
		return nil, err
	}
	if key.TargetOS != expected.TargetOS || key.TargetArch != expected.TargetArch || key.Triple != expected.Triple || key.CABI != expected.CABI || key.PointerWidthBits != expected.PointerWidthBits {
		return nil, fmt.Errorf("ABI model and layout resolver belong to different plans: %s and %s", expected, key)
	}
	physical, ok := physicalModels[plan.CABI.Name]
	if !ok {
		return nil, &UnresolvedModelError{OS: key.TargetOS, Arch: key.TargetArch, Triple: key.Triple, CModel: plan.CABI.Name}
	}
	identity := key.String()
	conventions, err := ResolveConventions(identity, []ConventionIdentity{
		{Family: ConventionSec, Model: "sec/" + physical.name, NativeSchema: NativeSchemaIdentity{Schema: ABISchema, CompilerABIVersion: NativeCompilerABIVersion}},
		{Family: ConventionC, Model: physical.name},
		{Family: ConventionSystem, Model: "system/" + physical.name},
	}, &SystemCEquivalence{PlanIdentity: identity, CModel: physical.name, SystemModel: "system/" + physical.name,
		Provenance: "platform registry: the system interface of " + key.TargetOS + "-" + key.TargetArch + " is its C interface"})
	if err != nil {
		return nil, err
	}
	return &Model{conventions: conventions, physical: physical, layouts: layouts, plan: key}, nil
}

// Conventions returns the resolved source families of the plan.
// Rules: rules/platform/abi.md — §§3–4.
func (model *Model) Conventions() ResolvedConventions { return model.conventions }

// PlanKey is the plan every plan of this model belongs to.
// Rules: package25 §32.
func (model *Model) PlanKey() string { return model.plan.String() }

// Ref returns the canonical reference of one family's resolved model.
// Rules: package25 §32; rules/platform/abi.md — §§3–4.
func (model *Model) Ref(family ConventionFamily) (ModelRef, error) {
	identity, err := model.conventions.Identity(family)
	if err != nil {
		return ModelRef{}, err
	}
	return ModelRef{Identity: identity, Physical: model.physical.name, Revision: ABISchema, PlanKey: model.plan.String()}, nil
}
