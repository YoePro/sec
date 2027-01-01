package secmlir

import (
	"bytes"
	stderrors "errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// TestPackage19Profiles checks independent source allocation modes and bounded
// policies through Sema, serialized Semantic IR and the schema-15 verifier.
// A lexical borrowed Arena never supplies an ambient context; unavailable
// providers stay boundaries. Physical providers belong to P27, strict nonzero
// proofs to P19-26. Rules: rules/mlir/packages/sec-mlir-dialect_package19.md
// §§132–135; rules/memory/arena.md §114A; rules/platform/target_profiles.md §41B.
func TestPackage19Profiles(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, arch := range []string{"armv7", "amd64"} {
		definition, ok := target.Find(target.Target{OS: "linux", Arch: arch})
		if !ok {
			t.Fatal(arch)
		}
		base, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"hosted", "embedded-arena", "noalloc", "freestanding"} {
			for _, policy := range []layout.BoundedMemoryPolicy{layout.BoundedMemoryPermissive, layout.BoundedMemoryStrict} {
				for _, fixture := range []string{"borrowed", "implicit", "guarded", "allocate", "ambient", "owned"} {
					t.Run(fmt.Sprintf("%s/%s/%s/%s", arch, mode, policy, fixture), func(t *testing.T) {
						plan := base
						plan.Profile, plan.Allocation = mode, layout.AssumedAllocation(mode)
						// Atomic facts are frozen for one profile.
						plan, err := definition.WithAtomicFacts(plan)
						if err != nil {
							t.Fatal(err)
						}
						resolved, err := target.ResolveTargetProfileWithPolicies(definition, "", "noalloc", "", layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.test.allocation"}, layout.OwnershipBookkeepingFacts{})
						if err != nil {
							t.Fatal(err)
						}
						plan.BoundedMemory = resolved.BoundedMemory
						path := "../../../testdata/lowering/package19_profiles/" + fixture + ".sec"
						source, err := os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						parsed := parser.New(lexer.NewWithFile(string(source), path)).Parse()
						if parsed.HasErrors {
							t.Fatal(parsed.Diagnostics)
						}
						analyzer := sema.NewAnalyzerWithScalarPlan(plan)
						errors := analyzer.Analyze(parsed.Program)
						// A noalloc profile rejects allocation effects even on existing backing.
						if mode == "noalloc" && (fixture == "allocate" || fixture == "ambient" || fixture == "owned") {
							if len(errors) == 0 {
								t.Fatal("noalloc accepted allocation")
							}
							hasViolation := false
							for _, diagnostic := range errors {
								if diagnostic.ID == diagnostics.NoAllocViolation {
									hasViolation = true
								}
								if diagnostic.ID != diagnostics.NoAllocViolation && !(policy == layout.BoundedMemoryStrict && fixture == "owned" && diagnostic.ID == diagnostics.ArenaDemandProofUnavailable) {
									t.Fatalf("unexpected noalloc diagnostic: %v", errors)
								}
							}
							if !hasViolation {
								t.Fatal("noalloc restriction lost:", errors)
							}
							return
						}
						// An unknown profile cannot invent a context from the lexical Arena.
						if mode == "freestanding" && fixture == "ambient" {
							if len(errors) != 1 || errors[0].ID != diagnostics.CollectionGrowthWithoutAllocationContext {
								t.Fatalf("unknown context: %v", errors)
							}
							return
						}
						if fixture == "owned" && mode == "embedded-arena" {
							// No provider is selected, so the constructor does not
							// exist (arena.md § 12(7)).
							missing, proof := 0, 0
							for _, diagnostic := range errors {
								switch {
								case strings.Contains(diagnostic.Message, "needs backing from an allocation provider"):
									missing++
								case diagnostic.ID == diagnostics.ArenaDemandProofUnavailable:
									proof++
								}
							}
							if missing != 1 || len(errors) != missing+proof || (proof == 1) != (policy == layout.BoundedMemoryStrict) {
								t.Fatalf("provider policy: %v", errors)
							}
							return
						}
						if fixture == "owned" && policy == layout.BoundedMemoryStrict {
							if len(errors) != 1 || errors[0].ID != diagnostics.ArenaDemandProofUnavailable {
								t.Fatalf("owned capacity proof: %v", errors)
							}
							return
						}
						if len(errors) != 0 {
							t.Fatal(errors)
						}
						module, err := semantic.Build(parsed.Program, analyzer, semantic.BuildOptions{RequestedModule: "main", SourceFiles: []string{path}, MaxPackage: 19})
						if fixture == "owned" && mode == "hosted" {
							// Owned backing comes from the system heap
							// provider (arena.md § 12(10); target_profiles.md § 41A(10)).
							if err != nil || !strings.Contains(semantic.Format(module), "arena.create-owned-fixed") {
								t.Fatalf("hosted owned creation: %v", err)
							}
							return
						}
						if fixture == "owned" {
							var boundary *sema.AllocationLoweringError
							if module != nil || !stderrors.As(err, &boundary) || boundary.Fact.CreatedDomain == "" || boundary.Fact.SelectedDomain != "" || boundary.Fact.Context.Profile != mode {
								t.Fatalf("provider boundary: %v", err)
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						data, err := semantic.Serialize(module)
						if err != nil {
							t.Fatal(err)
						}
						module, err = semantic.Deserialize(data)
						if err != nil {
							t.Fatal(err)
						}
						if module.BoundedMemory != plan.BoundedMemory {
							t.Fatal("policy provenance lost")
						}
						output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
						if policy == layout.BoundedMemoryStrict {
							if err == nil || len(output) != 0 || !strings.Contains(err.Error(), "capacity proof") {
								t.Fatalf("strict proof boundary: %v\n%s", err, output)
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						text := string(output)
						if !strings.Contains(text, `"sec.arena.create_borrowed"`) || strings.Contains(text, `"sec.arena.create_owned`) || strings.Contains(text, "malloc") {
							t.Fatalf("backing changed:\n%s", text)
						}
						if fixture == "ambient" {
							if !strings.Contains(text, `origin_plan = "target-provided:`+mode+`"`) {
								t.Fatalf("ambient context missing:\n%s", text)
							}
						} else if strings.Contains(text, "!sec.alloc_context") {
							t.Fatalf("explicit Arena gained hidden context:\n%s", text)
						}
						verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
						verify.Stdin = bytes.NewReader(output)
						if result, err := verify.CombinedOutput(); err != nil {
							t.Fatalf("%v\n%s\n%s", err, result, output)
						}
					})
				}
			}
		}
	}
}

// TestPackage19ProfileProviderGates checks actual target catalogs separately
// from the source allocation-mode contracts above: a family or policy cannot
// manufacture a provider, including a fixed pool on embedded/bare-metal.
// Rules: rules/platform/target_profiles.md §§41(4)–(7),41A(10),41B;
// rules/mlir/packages/sec-mlir-dialect_package19.md §§132–135.
func TestPackage19ProfileProviderGates(t *testing.T) {
	for _, platform := range []target.Target{
		{OS: "linux", Arch: "amd64"}, {OS: "freertos", Arch: "cortex-m4"}, {OS: "baremetal", Arch: "cortex-m4"},
	} {
		definition, ok := target.Find(platform)
		if !ok {
			t.Fatal(platform)
		}
		for _, policy := range []layout.BoundedMemoryFacts{
			{}, {Policy: layout.BoundedMemoryStrict, Provenance: "variant.test.allocation"},
		} {
			t.Run(fmt.Sprintf("%s/%s/%s", platform.OS, platform.Arch, policy.Policy), func(t *testing.T) {
				baseline, err := target.ResolveTargetProfileWithPolicies(definition, "", "", "", policy, layout.OwnershipBookkeepingFacts{})
				if err != nil {
					t.Fatal(err)
				}
				// Only a target with a catalog record has a provider.
				provider, activation := "", layout.AllocationDisabled
				if len(definition.AllocationProviders()) != 0 {
					provider, activation = layout.SystemHeapContract, layout.AllocationEnabled
				}
				if baseline.ProviderIdentity != provider || baseline.AllocationActivation != activation || baseline.BoundedMemory != policy.WithDefault() {
					t.Fatalf("family/policy invented provider or strictness: %+v", baseline)
				}
				for _, mode := range []string{"hosted", "embedded-arena"} {
					if mode == "hosted" && provider != "" {
						continue
					}
					if _, err := target.ResolveTargetProfileWithPolicies(definition, "", mode, "", policy, layout.OwnershipBookkeepingFacts{}); err == nil || !strings.Contains(err.Error(), "no verified default provider") {
						t.Fatalf("missing %s provider accepted: %v", mode, err)
					}
				}
				if _, err := target.ResolveTargetProfileWithPolicies(definition, "", "noalloc", "sec.system-heap.v1", policy, layout.OwnershipBookkeepingFacts{}); err == nil || !strings.Contains(err.Error(), "contradicts") {
					t.Fatalf("noalloc gained provider: %v", err)
				}
			})
		}
	}
}
