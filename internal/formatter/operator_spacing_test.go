package formatter

import (
	"strings"
	"testing"
)

// Every operator has one canonical spacing, `++` and `--` become compound
// assignments, and the contextual words x, in, not in, is and is not are
// spaced only where the parser confirmed them as operators.
// Rules: rules/foundations/operators.md — §§ 105, 106; rules/tooling/formatter.md — § 6.
func TestOperatorSpacingMatrix(t *testing.T) {
	for input, want := range map[string]string{
		"let q:=a+b*2-b/3%2":         "let q := a + b * 2 - b / 3 % 2",
		"let s:=a<<2|b&3^1":          "let s := a << 2 | b & 3 ^ 1",
		"let u:=a>>1":                "let u := a >> 1",
		"let c:=a<b&&b<=3||!f&&a!=b": "let c := a < b && b <= 3 || !f && a != b",
		"let d:=a==b":                "let d := a == b",
		"let e:=a>b":                 "let e := a > b",
		"let e:=a>=b":                "let e := a >= b",
		"let g:=-a":                  "let g := -a",
		"let h:=~ a":                 "let h := ~a",
		"let i:=+a":                  "let i := +a",
		"let j:=! f":                 "let j := !f",
		"let j:=- a":                 "let j := -a",
		"let g:=a- -b":               "let g := a - -b",
		"let g:=a*-b":                "let g := a * -b",
		"let g:=(-a)":                "let g := (-a)",
		"let g:=F(-a,-b)":            "let g := F(-a, -b)",
		"let g:=p[-a]":               "let g := p[-a]",
		"return -a":                  "return -a",
		"return - a":                 "return -a",
		"let k:=a in 1..3":           "let k := a in 1..3",
		"let k:=a in 1 ..< 3":        "let k := a in 1..<3",
		"let m:=a   not   in   p":    "let m := a not in p",
		"let n:=o is   not None":     "let n := o is not None",
		"let n:=o   is None":         "let n := o is None",
		"let w:=l   x   r":           "let w := l x r",
		"let v:=p [ 1 ]":             "let v := p[1]",
		"let v:=p [1 .. 2]":          "let v := p[1..2]",
		"let v:=E . A":               "let v := E.A",
		"let v:=F (a,b)":             "let v := F(a, b)",
		"let v:=o . Count":           "let v := o.Count",
		"let y:=t+\"a\"":             "let y := t + \"a\"",
		"let mut z:=a":               "let mut z := a",
		"z+=1":                       "z += 1",
		"z-=2":                       "z -= 2",
		"z*=3":                       "z *= 3",
		"z/=3":                       "z /= 3",
		"z%=3":                       "z %= 3",
		"z<<=1":                      "z <<= 1",
		"z>>=1":                      "z >>= 1",
		"z&=1":                       "z &= 1",
		"z|=1":                       "z |= 1",
		"z^=1":                       "z ^= 1",
		"z++":                        "z += 1",
		"z--":                        "z -= 1",
		"z=a":                        "z = a",
		"t<-u":                       "t <- u",
		"let ab:<-t":                 "let ab :<- t",
		"let x:=5":                   "let x := 5",
		"let aa:=x*x":                "let aa := x * x",
		"let ac:=(a+b)*(a-b)":        "let ac := (a + b) * (a - b)",
		"let x:=x":                   "let x := x",
		"F(x)":                       "F(x)",
		"let r:=ref a":               "let r := ref a",
		"let r:=* p":                 "let r := *p",
		"let r:=a* *p":               "let r := a * *p",
		"* p=3":                      "*p = 3",
	} {
		source := "module main\n\nfn Run() void {\n    " + input + "\n}\n"
		got := Format(Source{Text: source}, Options{}).Text
		if !strings.Contains(got, "\n    "+want+"\n") {
			t.Errorf("%q formats as:\n%s\nwant %q", input, got, want)
		}
		if again := Format(Source{Text: got}, Options{}).Text; again != got {
			t.Errorf("%q is not stable", input)
		}
	}
	binding := "module main\n\nfn Run(o: Option[int]) void {\n    if o  is   Some(q) {\n        discard q\n    }\n}\n"
	if got := Format(Source{Text: binding}, Options{}).Text; !strings.Contains(got, "if o is Some(q) {") {
		t.Errorf("option binding test:\n%s", got)
	}
}
