package layout

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// PlanFingerprints are the domain-specific semantic fingerprints of one
// resolved plan and their composite (platform_model.md § 23). Each is
// computed from canonical resolved meaning only, never from display text,
// registry order or the provenance that produced the value, and each covers
// every fact its domain's results can depend on. MD-152 §41B(3) explicitly
// includes bounded-memory selection provenance.
type PlanFingerprints struct {
	Architecture string
	Layout       string
	Memory       string
	Runtime      string
	Execution    string
	ABI          string
	Link         string
	Plan         string
	// Optimization covers what changes generated code without changing what
	// the program or its environment means. It is not part of Plan.
	Optimization string
	// Bindings is the fingerprint of the selected C binding environment, and
	// empty for a plan without one.
	Bindings string `json:",omitempty"`
	// Contracts is the fingerprint of the authorized external analysis
	// contracts, and empty for a plan that authorizes none.
	Contracts string `json:",omitempty"`
}

// WithContracts returns the fingerprints of the same plan with its authorized
// external contracts. A contract states stack use and reentry, so what depends
// on the execution domain and on the plan is not reused when the trust
// changes; layout, ABI and the other domains are. An empty fingerprint changes
// nothing.
// Rules: rules/platform/platform_model.md — § 23; rules/platform/ffi.md — § 57.6;
// rules/projects/projects.md — § 54.
func (f PlanFingerprints) WithContracts(contracts string) PlanFingerprints {
	if contracts == "" {
		return f
	}
	digest := func(domain, fingerprint string) string {
		encoded, _ := json.Marshal([]string{"sec.plan-fingerprint/2", domain, "analysis-contracts", contracts, fingerprint})
		sum := sha256.Sum256(encoded)
		return hex.EncodeToString(sum[:])
	}
	f.Execution, f.Plan = digest("execution", f.Execution), digest("plan", f.Plan)
	f.Contracts = contracts
	return f
}

// WithBindings returns the fingerprints of the same plan with a selected C
// binding environment. A c:: alias of the environment decides the type of a
// field or a parameter, so the layout and ABI domains depend on it, and the
// plan with them. An empty fingerprint changes nothing.
// Rules: rules/platform/platform_model.md — §§ 23, 31(4); rules/platform/ffi.md — § 56(7).
func (f PlanFingerprints) WithBindings(bindings string) PlanFingerprints {
	if bindings == "" {
		return f
	}
	digest := func(domain, fingerprint string) string {
		encoded, _ := json.Marshal([]string{"sec.plan-fingerprint/2", domain, "c-bindings", bindings, fingerprint})
		sum := sha256.Sum256(encoded)
		return hex.EncodeToString(sum[:])
	}
	f.Layout, f.ABI, f.Plan = digest("layout", f.Layout), digest("abi", f.ABI), digest("plan", f.Plan)
	f.Bindings = bindings
	return f
}

// Fingerprints computes the plan's domain fingerprints.
// Rules: rules/platform/platform_model.md — §§ 20(13), 23, 27;
// rules/concurrency/ipc.md — §118 (selected IPC capability meaning).
// rules/concurrency/mutex.md — §60 (selected lock capability meaning).
// rules/concurrency/cancellation.md — §24 (selected physical-thread capability).
// rules/concurrency/channels.md — §56 (channel combinations and sender bounds).
// rules/concurrency/scheduling.md — §47 (scheduler declarations and resource bounds).
// rules/concurrency/atomics.md — § 37A(14) (atomic capability meaning and key schema).
// rules/platform/target_profiles.md — § 41A(9) (heap provider record).
// rules/mlir/packages/sec-mlir-dialect_package20.md — §83 (binary float contract).
func (p ResolvedScalarPlan) Fingerprints() PlanFingerprints {
	digest := func(domain string, facts ...any) string {
		encoded, _ := json.Marshal(append([]any{"sec.plan-fingerprint/2", domain}, facts...))
		sum := sha256.Sum256(encoded)
		return hex.EncodeToString(sum[:])
	}
	cabi := p.CABI.semanticFacts()
	references := p.References.semanticFacts()
	floats := p.Float.semanticFacts()
	fingerprints := PlanFingerprints{
		Architecture: digest("architecture", p.TargetArch, p.PointerWidthBits, p.Endianness, p.Atomics.semanticFacts(), floats, p.CPU.Name, p.CPU.Features),
		Layout:       digest("layout", p.PointerWidthBits, p.Endianness, cabi, references, p.Alignments.canonical(), p.AtomicAlignments.canonical()),
		Memory:       digest("memory", p.Profile, p.Heap.Identity(), p.AllocationCapabilities().semanticFacts(), p.BoundedMemory.WithDefault(), p.Ownership.WithDefault(), canonicalAddressDomains(p.AddressDomains), references, p.PointerWidthBits, p.IPC.semanticFacts(), p.Mutex.semanticFacts(), p.PhysicalThreads.semanticFact(), p.Channels.semanticFacts(), p.Scheduling.semanticFacts()),
		Runtime:      digest("runtime", p.TargetOS, p.Profile, p.Heap.Identity(), p.IPC.semanticFacts(), p.Mutex.semanticFacts(), p.PhysicalThreads.semanticFact(), p.Channels.semanticFacts(), p.Scheduling.semanticFacts(), p.Capabilities, floats),
		Execution:    digest("execution", p.TargetOS, p.TargetArch, p.Profile, p.IPC.semanticFacts(), p.Mutex.semanticFacts(), p.PhysicalThreads.semanticFact(), p.Channels.semanticFacts(), p.Scheduling.semanticFacts(), p.Capabilities),
		ABI:          digest("abi", p.TargetOS, p.TargetArch, p.ABI, cabi),
		Link:         digest("link", p.TargetOS, p.TargetArch, p.LLVMTriple, p.ABI, p.Heap.Identity()),
		Optimization: digest("optimization", p.CPU.Tune),
	}
	fingerprints.Plan = digest("plan", fingerprints.Architecture, fingerprints.Layout, fingerprints.Memory,
		fingerprints.Runtime, fingerprints.Execution, fingerprints.ABI, fingerprints.Link)
	return fingerprints
}

// canonicalAddressDomains normalizes producer order without changing supplied
// facts. Validated plans have unique identities; nil/empty both supply no domain.
// Rules: rules/platform/platform_model.md §§10,23,28; MD-111 §§1(6)-(7).
func canonicalAddressDomains(domains []AddressDomain) []AddressDomain {
	result := append([]AddressDomain(nil), domains...)
	sort.Slice(result, func(i, j int) bool { return result[i].Identity < result[j].Identity })
	return result
}

// semanticFacts preserves the canonical ABI identity and every representation
// property, excluding only the descriptive data-model spelling. An undefined
// model provides no C ABI facts, regardless of unused field contents.
// Rules: rules/platform/platform_model.md §23; rules/platform/abi.md §19.
func (model CABIModel) semanticFacts() CABIModel {
	if !model.Defined() {
		return CABIModel{}
	}
	model.DataModelSpelling = ""
	return model
}

// semanticFacts resolves the reference policy's defined defaults before hashing,
// retaining proof/strategy identities because they can affect permitted checks.
// Rules: rules/platform/platform_model.md §23;
// rules/memory/reference_model.md §§33-34; rules/memory/arena.md §39 (MD-140).
func (policy ResolvedReferencePolicy) semanticFacts() ResolvedReferencePolicy {
	policy.LogicalEpochBits = policy.EpochBits()
	if policy.ArenaExhaustion == "" {
		policy.ArenaExhaustion = ArenaEpochPanic
	}
	return policy
}

// semanticFacts retains every established float guarantee; flags in an unknown
// contract establish nothing. This key is not proof of executable support.
// Rules: rules/platform/platform_model.md §§9,23;
// rules/mlir/packages/sec-mlir-dialect_package20.md §83.
func (facts FloatCapabilities) semanticFacts() FloatCapabilities {
	if !facts.Known {
		return FloatCapabilities{}
	}
	return facts
}
