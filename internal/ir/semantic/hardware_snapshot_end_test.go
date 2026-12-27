package semantic

import (
	"os"
	"strings"
	"testing"
)

// Only the source reads and writes hardware. Ending, moving, replacing or
// copying a snapshot of a register, or ending a view of the register itself,
// adds no access.
//
// Rules:
//   - rules/memory/destruction.md — § 26(1)–(3)
//   - rules/memory/copy_move.md — §§ 19.1–19.2
func TestEndingRegisterSnapshotAddsNoHardwareAccess(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/semantic_ir/hardware_binding_root.sec")
	if err != nil {
		t.Fatal(err)
	}
	declarations, _, found := strings.Cut(string(source), "fn main()")
	if !found {
		t.Fatal("fixture has no main")
	}
	declarations = strings.Replace(declarations, "fn Enable() void", "fn Snapshot() Control { return Read() }\n    fn Enable() void", 1)
	for _, test := range []struct {
		name, body string
		reads      int
	}{
		{"discarded", "    let snap := control.Snapshot()\n    discard snap", 1},
		{"scope exit", "    let snap := control.Snapshot()\n    if snap.Enabled { return 1 }", 1},
		{"inner scope", "    if flag {\n        let snap := control.Snapshot()\n        if snap.Enabled { return 1 }\n    }", 1},
		{"copied", "    let snap := control.Snapshot()\n    let other := snap\n    if snap.Enabled && other.Enabled { return 1 }", 1},
		{"moved", "    let snap := control.Snapshot()\n    let other :<- snap\n    if other.Enabled { return 1 }", 1},
		{"replaced", "    let mut snap := control.Snapshot()\n    snap = control.Snapshot()\n    if snap.Enabled { return 1 }", 2},
		{"unused result", "    discard control.Snapshot()", 1},
		{"no snapshot", "    let other := flag\n    if other { return 1 }", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, err := buildPackage15Source(t, declarations+"fn Use(flag: bool) int {\n"+test.body+"\n    if flag { return 2 }\n    return 0\n}\nfn main() int { return Use(true) }\n", "x86_64-pc-linux-gnu")
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			// A hardware member is a call of its hardware variant, which holds
			// the one observation Read() asks for.
			reads, others := 0, 0
			for _, function := range module.Functions {
				if function.Name != "Use" {
					continue
				}
				for _, block := range function.Blocks {
					for _, op := range block.Operations {
						switch {
						case strings.Contains(string(op.Callee), "Snapshot[hardware]"):
							reads++
						case strings.Contains(string(op.Callee), "[hardware]"),
							strings.HasPrefix(string(op.Kind), "register.hw.") && op.Kind != OpHardwareBind:
							others++
						}
					}
				}
			}
			if reads != test.reads || others != 0 {
				t.Fatalf("%d reads and %d other accesses, want %d reads", reads, others, test.reads)
			}
		})
	}
}
