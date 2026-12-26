package semantic

import (
	"strings"
	"testing"
)

// An unsafe operation in an unsafe block expression keeps the authorization of
// that block, the block authorizes nothing after it, and a local block result
// does not hide a panic from the effects of its function.
// Rules: rules/memory/unsafe.md — §§ 4, 5; rules/compiler/semantic_ir.md — § 47(3);
// rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — §§ 5(5), 7(1), 8(4), B59.
func TestUnsafeProvenanceVerifier(t *testing.T) {
	const source = `module main

unsafe fn Raw(value: int) int {
    return value
}

fn F(input: int) int {
    let value := unsafe {
        let read := Raw(input)
        return read
    }
    unsafe {
        discard Raw(value)
    }
    let direct := unsafe Raw(value)
    return direct
}
`
	calls := func(module *Module) (*Function, []*Operation) {
		for _, fn := range module.Functions {
			var found []*Operation
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if block.Operations[index].Kind == OpDirectCall {
						found = append(found, &block.Operations[index])
					}
				}
			}
			if len(found) == 3 {
				return fn, found
			}
		}
		return nil, nil
	}
	for name, test := range map[string]struct {
		mutate func(fn *Function, calls []*Operation)
		want   string
	}{
		"unchanged":                             {func(*Function, []*Operation) {}, ""},
		"block scope lost":                      {func(fn *Function, _ []*Operation) { fn.UnsafeScopes = fn.UnsafeScopes[1:] }, "no unsafe authorization"},
		"statement scope lost":                  {func(fn *Function, _ []*Operation) { fn.UnsafeScopes = fn.UnsafeScopes[:1] }, "no unsafe authorization"},
		"direct marker lost":                    {func(_ *Function, calls []*Operation) { calls[2].UnsafeAuthorization = nil }, "no unsafe authorization"},
		"scope used after its end":              {func(fn *Function, calls []*Operation) { calls[2].UnsafeAuthorization = &fn.UnsafeScopes[0].Marker }, "ends before it"},
		"function authorization inside a scope": {func(fn *Function, calls []*Operation) { calls[0].UnsafeAuthorization = &fn.Location }, "lost the authorization"},
		"record without its scope":              {func(fn *Function, _ []*Operation) { fn.Unsafe, fn.UnsafeScopes = true, nil }, "lost its lexical unsafe scope"},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, source, 17)
			if err != nil {
				t.Fatal(err)
			}
			fn, found := calls(module)
			if fn == nil || len(fn.UnsafeScopes) != 2 {
				t.Fatalf("lowered form changed:\n%s", Format(module))
			}
			test.mutate(fn, found)
			err = Verify(module)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("verify = %v, want %q", err, test.want)
			}
		})
	}

	module, err := analyzedModule(t, "module main\n\nfn F(input: int) int {\n    let value := {\n        return input + 1\n    }\n    return value\n}\n", 17)
	if err != nil {
		t.Fatal(err)
	}
	module.Functions[0].NoPanic = true
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "anic") {
		t.Fatalf("a block result hid the panic of its body: %v", err)
	}
}
