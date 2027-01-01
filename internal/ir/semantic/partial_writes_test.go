package semantic

import "testing"

// TestPartialWriteOperations checks the shape of a checked write to a part: the
// elements are read one at a time from their storage, the array is neither
// loaded nor rebuilt, nothing is allocated, and the one write follows the
// checks of every enclosing value.
// Rules: rules/types/contracts.md — §§ 17.1(5)-(6), 17.3.
func TestPartialWriteOperations(t *testing.T) {
	for _, test := range []struct {
		name, body string
		// reads are the elements and parts the checks read, panics the
		// violations without a handler.
		reads, panics int
	}{
		{"element", "fn F(ids: ref mut Ids, i: int) void {\n ids[i] = 3\n}\n", 1, 1},
		{"compound", "fn F(ids: ref mut Ids, i: int) void {\n ids[i] += 3\n}\n", 2, 1},
		// The inner check reads an element; the outer one the unchanged
		// elements of both rows and the other row's written position.
		{"nested", "fn F(rows: ref mut Rows, i: int) void {\n rows[i][1] = 3\n}\n", 4, 2},
		{"field", "fn F(points: ref mut Points) void {\n points[0].Y = 3\n}\n", 3, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, err := analyzedModule(t, `module main
type Ids int[3] unique
type Rows Ids[2] unique
type Point struct {
    X: int,
    Y: int,
}
type Points Point[2] unique
`+test.body, 19)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			counts := map[OpKind]int{}
			for _, fn := range module.Functions {
				if fn.Name != "F" {
					continue
				}
				for _, block := range fn.Blocks {
					for _, op := range block.Operations {
						counts[op.Kind]++
					}
				}
			}
			if counts[OpPlaceWrite] != 1 || counts[OpPanic] != test.panics || counts[OpPlaceRead] != test.reads {
				t.Errorf("writes %d, panics %d, reads %d", counts[OpPlaceWrite], counts[OpPanic], counts[OpPlaceRead])
			}
			for _, kind := range []OpKind{OpStorageLoad, OpArrayReplace, OpStructReplaceField, OpArrayExtract} {
				if counts[kind] != 0 {
					t.Errorf("%s used %d times", kind, counts[kind])
				}
			}
		})
	}
}

// TestMembershipPartialWriteOperations checks a write into a value with a
// membership contract: the candidate is compared part by part with the listed
// values through its storage, and the whole value is neither loaded nor rebuilt.
// Rules: rules/types/contracts.md — §§ 5(5), 17.1(5)-(6).
func TestMembershipPartialWriteOperations(t *testing.T) {
	for name, body := range map[string]string{
		"struct": "fn F(c: ref mut Corner, x: int) void {\n c.X = x\n}\n",
		"array":  "fn F(p: ref mut Pair, i: int, x: int) void {\n p[i] = x\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, `module main
type Point struct {
    X: int,
    Y: int,
}
type Corner Point in [Point { X: 0, Y: 0 }, Point { X: 1, Y: 1 }]
type Pair int[2] in [[1, 2], [3, 4]]
`+body, 19)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			writes, panics := 0, 0
			for _, fn := range module.Functions {
				if fn.Name != "F" {
					continue
				}
				for _, block := range fn.Blocks {
					for _, op := range block.Operations {
						switch op.Kind {
						case OpPlaceWrite:
							writes++
						case OpPanic:
							panics++
						case OpStorageLoad, OpArrayReplace, OpStructReplaceField, OpArrayExtract, OpArrayConstruct, OpStructConstruct:
							t.Errorf("%s in a partial write", op.Kind)
						}
					}
				}
			}
			if writes != 1 || panics != 1 {
				t.Errorf("%d writes, %d panics", writes, panics)
			}
		})
	}
}
