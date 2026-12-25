package sema

import "testing"

// A live element or view of an owning array stored behind a reference
// parameter keeps the array from structural change through that reference.
// Rules: rules/collections/collections.md — §§ 6-8; rules/memory/borrowing.md — § 5;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 77-78.
func TestDynamicFieldBorrowsThroughReferences(t *testing.T) {
	prelude := "type Box struct { Items: int[], }\nfn Pick(b: ref Box) ref Box { return b }\nfn First(b: ref Box) ref int { return ref b.Items[0] }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"element then append", "fn F(b: ref mut Box) int {\n let r := ref b.Items[0]\n discard b.Items.Append(1)\n return *r\n}", "cannot Append b.Items while it is shared borrowed"},
		{"view then clear", "fn F(b: ref mut Box) int {\n let v: ref int[] := ref b.Items[0..0]\n b.Items.Clear()\n return v[0]\n}", "cannot Clear b.Items while it is shared borrowed"},
		{"append while iterating", "fn F(b: ref mut Box) int {\n for x in b.Items { discard b.Items.Append(x) }\n return 0\n}", "while the enclosing for loop iterates b.Items"},
		{"element through a call then append", "fn F(b: ref mut Box) int {\n let r := ref Pick(b).Items[0]\n discard b.Items.Append(1)\n return *r\n}", "while it is shared borrowed"},
		{"returned element then append", "fn F(b: ref mut Box) int {\n let r := First(b)\n discard b.Items.Append(1)\n return *r\n}", "while it is shared borrowed"},
		{"element of a borrowed element then append", "fn F(b: ref mut Box[]) int {\n let r := ref b[0].Items[0]\n discard b[0].Items.Append(1)\n return *r\n}", "while it is shared borrowed"},
		{"ended borrow", "fn F(b: ref mut Box) int {\n let first := *(ref b.Items[0])\n discard b.Items.Append(1)\n return first\n}", ""},
		{"write through shared reference", "fn F(b: ref Box) void {\n b.Items[0] = 1\n}", "cannot"},
	})
}
