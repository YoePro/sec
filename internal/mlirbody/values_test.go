package mlirbody

import (
	"strings"
	"testing"
)

// Rules: rules/tooling/lsp.md — § 37
func TestValues(t *testing.T) {
	roles := map[Role]string{Use: "", Binding: "=", Unclear: "?"}
	for _, test := range []struct{ text, want string }{
		{"%r = arith.addi %a, %b : i32\nfunc.return %r : i32", "r= a b r"},
		{"// %a\n\"%a\"() { t = \"%b \\\" %c\" } : () -> ()", ""},
		{"%x:2, %y = foo.bar(%a, %b#1) : (i32, i32) -> i32", "x= y= a b"},
		{"%c = arith.cmpi eq, %a, %b : i32", "c= a b"},
		{"%0 = func.call @f(%a, %b) : (i32, i32) -> i32", "0= a b"},
		{"func.func @g(%a: i32, %b: i32) { func.return }", "a= b="},
		{"cf.cond_br %c, ^bb1(%a : i32), ^bb2\n^bb1(%x: i32):\n  cf.br ^bb2", "c a x="},
		{"^bb1(%x: i32, %y: i32):", "x= y="},
		{"\"a.b\"(%a)[^bb1(%b : i32)] : (i32) -> ()", "a b"},
		{"scf.for %i = %a to %b step %s iter_args(%x = %y) -> (i32) {\n scf.yield %x : i32\n}", "i= a b s x= y x"},
		{"affine.parallel (%i, %j) = (0, 0) to (%n, 10) {}", "i= j= n"},
		{"linalg.generic ins(%a : t) outs(%b : t) {\n^bb0(%x: f32, %y: f32):\n}", "a b x= y="},
		{"gpu.launch blocks(%a, %b) in (%c = %d) {}", "a? b? c= d"},
		{"%h$F6$jd = a.b %n.x_1-2", "h$F6$jd= n.x_1-2"},
		{"%p = llvm.load %a {k = 1 : i64} : !llvm.ptr -> i32", "p= a"},
		{"memref.store %v, %m[%i, %j] : memref<4x4xf32>", "v m i j"},
		{"%", ""},
		{"((( %a", "a"},
		{"))) %a \"", "a"},
	} {
		var got []string
		for _, value := range Values(test.text) {
			if value.Name == "" {
				continue
			}
			if test.text[value.Start:value.End] != value.Name || test.text[value.Start-1] != '%' {
				t.Errorf("%q: wrong span for %q", test.text, value.Name)
			}
			got = append(got, value.Name+roles[value.Role])
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("%q:\n got %s\nwant %s", test.text, strings.Join(got, " "), test.want)
		}
	}
}

func FuzzValues(f *testing.F) {
	f.Add("%a = \"x\\")
	f.Add("^b(%a: i32): { @\"")
	f.Fuzz(func(t *testing.T, text string) {
		for _, value := range Values(text) {
			if value.Start < 1 || value.End < value.Start || value.End > len(text) || text[value.Start:value.End] != value.Name {
				t.Fatalf("%q: %+v", text, value)
			}
		}
	})
}
