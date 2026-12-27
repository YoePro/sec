package sema

import (
	"strings"
	"testing"
)

const storageTransferPrelude = `module main
type Status register[8] { Value: bit[8], }
impl Status {
	fn Snapshot() Status { return self }
}
@address(StatusEndpoint)
let status: Status
hardware region RegisterSpace {
    domain: "cpu-physical",
    kind: HardwareRegionKind.MMIO,
    base: 0x40020000,
    size: 0x10000,
    readable: true,
    writable: true,
}
hardware resource StatusState { width: 8, }
hardware endpoint StatusEndpoint {
    kind: HardwareEndpointKind.MemoryMapped,
    region: RegisterSpace,
    resource: StatusState,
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
type Buf struct { id: int }
fn See(v: int) void { discard v }
impl Buf { free { See(self.id) } }
type Box struct { value: Status }
fn Eat(-> value: Status) void { discard value }
fn EatBuf(-> value: Buf) void { discard value }
`

// Storage that is a Place only by representation is not an owner to move from:
// an addressed register in every position that transfers ownership, and storage
// a raw pointer reaches. The pointer itself is a plain value.
//
// Rules:
//   - rules/memory/ownership.md — § 30
//   - rules/memory/copy_move.md — §§ 19.1–19.2
func TestNonOwningStorageTransferMatrix(t *testing.T) {
	const volatile = "volatile/MMIO storage status"
	for _, test := range []struct{ name, body, want string }{
		{"initialization", "    let moved :<- status\n    discard moved", volatile},
		{"assignment", "    let mut held := status.Snapshot()\n    held <- status\n    discard held", "cannot assign HardwareInstance[Status] to Status"},
		{"argument", "    Eat(<-status)", "argument 1 to Eat must be Status, got HardwareInstance[Status]"},
		{"field", "    let box := Box { value: <-status }\n    discard box", volatile},
		{"element", "    let all := [<-status]\n    discard all", volatile},
		{"payload", "    let some := Some(<-status)\n    discard some", volatile},
		{"capture", "    let read := capture(<-status) fn() void { }\n    read()", "cannot capture non-local declaration status"},
		{"snapshot", "    let held := status.Snapshot()\n    Eat(<-held)", ""},
		{"raw pointee initialization", "    unsafe {\n        let moved :<- *p\n        discard moved\n    }", "RawPtr is not a safe reference and has no dereference operator"},
		{"raw pointee argument", "    unsafe {\n        EatBuf(<-*p)\n    }", "RawPtr is not a safe reference and has no dereference operator"},
		{"raw pointee field", "    unsafe {\n        let pair := Some(<-*p)\n        discard pair\n    }", "RawPtr is not a safe reference and has no dereference operator"},
		{"raw read", "    unsafe {\n        let taken := p.Read()\n        discard taken\n    }", "RawPtr.Read cannot copy Buf because it is not copyable"},
		{"raw pointer", "    let other := p\n    discard other", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			parameter := ""
			if strings.HasPrefix(test.name, "raw") {
				parameter = "p: RawPtr[Buf]"
			}
			errors := analyzeSourceRaw(t, storageTransferPrelude+"fn F("+parameter+") void {\n"+test.body+"\n}\n")
			for _, err := range errors {
				t.Log(err)
			}
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatal("rejected")
				}
				return
			}
			for _, err := range errors {
				if strings.Contains(err.Message, test.want) {
					return
				}
			}
			t.Fatalf("want an error naming %q", test.want)
		})
	}
}
