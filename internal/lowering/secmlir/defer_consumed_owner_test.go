package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// A defer that consumes a captured owner moves it out of the capture Place and
// cancels the owner's automatic cleanup inside the defer region, so the owner
// is not destroyed again when its own cleanup would run after the defer. A
// conditional consume cancels only on the consuming path; a defer registered
// on one path consumes an owner whose cleanup is active there; an owned
// parameter consumed by a defer behaves like a local owner. Semantic IR and the
// real dialect (including --sec-verify-cleanups) verify every case.
// Rules: rules/control-flow/defer.md — §§ 9–11, 25;
// rules/memory/destruction.md — § 8.
func TestDeferConsumedOwnerCancelsOwnerCleanup(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	cases := []struct {
		name, body string
	}{
		{"move", `fn F(-> owned: Arena) void {
    let mut arena :<- owned
    defer {
        Consume(<-arena)
    }
}`},
		{"conditional-consume", `fn F(-> owned: Arena, flag: bool) void {
    let mut arena :<- owned
    defer {
        if flag {
            Consume(<-arena)
        }
    }
}`},
		{"conditional-registration", `fn F(-> owned: Arena, flag: bool) void {
    let mut arena :<- owned
    if flag {
        defer {
            Consume(<-arena)
        }
    }
}`},
		{"immutable-local", `fn F(-> owned: Arena) void {
    let arena :<- owned
    defer {
        Consume(<-arena)
    }
}`},
		{"owned-parameter", `fn F(-> arena: Arena) void {
    defer {
        Consume(<-arena)
    }
}`},
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n\nfn Consume(-> arena: Arena) void {\n    discard arena\n}\n\n" + tc.body + "\n\nfn main() int {\n    return 0\n}\n"
			module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			var function *semantic.Function
			for _, candidate := range module.Functions {
				if candidate.Name == "F" || strings.HasSuffix(candidate.Name, ".F") {
					function = candidate
				}
			}
			if function == nil {
				t.Fatalf("no F:\n%s", semantic.Format(module))
			}
			actions := map[uint32]bool{}
			var regions []*semantic.Region
			var walk func(blocks []*semantic.Block)
			walk = func(blocks []*semantic.Block) {
				for _, block := range blocks {
					for _, op := range block.Operations {
						if op.Kind == semantic.OpCleanupTrackOwned {
							actions[op.Cleanup.Action] = true
						}
						if op.Kind == semantic.OpCleanupDeferRegister {
							regions = append(regions, op.Region)
						}
					}
				}
			}
			walk(function.Blocks)
			if len(regions) != 1 || len(actions) == 0 {
				t.Fatalf("want one defer and a tracked owner:\n%s", semantic.Format(module))
			}
			var kinds []string
			for _, block := range regions[0].Blocks {
				for _, op := range block.Operations {
					kind := string(op.Kind)
					if op.Kind == semantic.OpCleanupCancel && actions[op.Cleanup.Action] {
						kind += ":owner"
					}
					kinds = append(kinds, kind)
				}
			}
			got := strings.Join(kinds, " ")
			if !strings.Contains(got, "own.move-from-place") || !strings.Contains(got, "cleanup.cancel:owner") ||
				strings.Index(got, "own.move-from-place") > strings.Index(got, "cleanup.cancel:owner") {
				t.Fatalf("defer must move the owner out of its capture and cancel its cleanup, got %s:\n%s", got, semantic.Format(module))
			}
			if strings.Contains(got, "place.read") && !strings.Contains(got, "own.move-from-place") {
				t.Fatalf("defer copies the owner instead of moving it: %s", got)
			}
			output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}
