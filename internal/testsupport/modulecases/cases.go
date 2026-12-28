// Package modulecases holds one table of small multi-module projects that the
// compiler and the language server must judge the same way.
// Rules: rules/projects/modules.md — §§ 3-16, 21, 24.
package modulecases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Case is one project. Files maps project-relative paths to source text and
// Entry is the file to analyze. A valid case has no Message. Otherwise File,
// Code and Message identify the diagnostic: an empty Code is a diagnostic
// that has no published identity yet, and "parse" one from the parser.
type Case struct {
	Name    string
	Files   map[string]string
	Entry   string
	Code    string
	File    string
	Message string
}

// Write creates the project of c in a temporary directory and returns the
// path of its entry file. manifest is the text of a valid project manifest.
func (c Case) Write(t *testing.T, manifest string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{".sec/sec.toml": strings.Replace(manifest, `module = "suite"`, `module = "main"`, 1)}
	for path, text := range c.Files {
		files[path] = text + "\n"
	}
	for path, text := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, filepath.FromSlash(c.Entry))
}

// Cases follows the required validation tests of modules.md § 24.
var Cases = []Case{
	{
		Name:  "hidden requirement implemented elsewhere",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
type Own struct { n: int }
impl Own implements lib.Part {
 fn Size() int { return self.n }
 fn _Inner() int { return self.n }
}
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Part {
 fn Size() int
 fn _Inner() int
}`,
		},
		Code: "S1107", File: "main.sec",
		Message: `type Own cannot implement lib.Part: other modules cannot see its requirement _Inner`,
	},
	{
		Name:  "nested type of an imported generic instance",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
fn main() int {
 let box := lib.Box[int] { item: 4 }
 let mark: lib.Box[int].Mark := box.Marked()
 return mark.item
}`,
			"app/lib/a.sec": `module lib
type Box[T] struct { item: T }
impl Box[T] {
 type Mark struct { item: T }
 fn Marked() Mark { return Mark { item: self.item } }
}`,
		},
	},
	{
		Name:  "types via alias everywhere",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import o "app/orders"
type H struct { t: o.T, l: list[o.T] }
fn f(y: o.E) o.E { if y == o.E.B { return o.E.A }
 match y { o.E.A => { return y } o.E.B => { return y } } }
fn main() int { let t: o.T := o.T{X: 1}
 let g := fn(q: o.T) int { return q.X }
 let e := f(o.E.A)
 if e == o.E.B { return t.X }
  return g(o.T{X: 2}) + o.L }`,
			"app/orders/a.sec": `module orders
enum E { A, B }
let L := 3
type T struct { X: int }`,
		},
	},
	{
		Name:  "param like foreign module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
type P struct { X: int }
impl P { fn B() int { return self.X } }
fn f(two: P) int { return two.B() }
fn main() int { return f(P{X: 1}) + orders.B() }`,
			"app/orders/a.sec": `module orders
import "app/two"
fn B() int { return two.B() }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "entry name same as import",
		Entry: "order/main.sec",
		Files: map[string]string{
			"order/main.sec": `module order
import c "customer/order"
fn _a() int { return 1 }
fn A() int { return c.A() + _a() }`,
			"customer/order/a.sec": `module order
fn A() int { return _a() }
fn _a() int { return 2 }`,
		},
	},
	{
		Name:  "entry same name private",
		Entry: "order/main.sec",
		Files: map[string]string{
			"order/main.sec": `module order
import c "customer/order"
fn A() int { return c._a() }`,
			"customer/order/a.sec": `module order
fn _a() int { return 2 }`,
		},
		Code: "", File: "order/main.sec",
		Message: `function customer/order._a is not accessible from module order`,
	},
	{
		Name:  "project named io",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/io"
fn main() int { return io.A() }`,
			"app/io/a.sec": `module io
fn A() int { return 2 }`,
		},
	},
	{
		Name:  "overloads in one file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B(1) }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }
fn B(x: int) int { return x }`,
		},
	},
	{
		Name:  "overloads in two entry files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn B() int { return 1 }
fn main() int { return B(1) }`,
			"b.sec": `module main
fn B(x: int) int { return x }`,
		},
	},
	{
		Name:  "overloads in the entry file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn B() int { return 1 }
fn B(x: int) int { return x }
fn main() int { return B(1) }`,
		},
	},
	{
		Name:  "one file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { return 0 }`,
		},
	},
	{
		Name:  "module of two files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return C() }`,
			"app/orders/b.sec": `module orders
fn C() int { return _d() }
fn _d() int { return 3 }`,
		},
	},
	{
		Name:  "two module names in one directory",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
			"app/orders/b.sec": `module status
fn C() int { return 3 }`,
		},
		Code: "S1158", File: "main.sec",
		Message: `b.sec declares module status`,
	},
	{
		Name:  "module name differs from directory",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return 0 }`,
			"app/orders/a.sec": `module other
fn B() int { return 1 }`,
		},
		Code: "S1158", File: "main.sec",
		Message: `requires module orders`,
	},
	{
		Name:  "entry differs from directory",
		Entry: "app/orders/main.sec",
		Files: map[string]string{
			"app/orders/main.sec": `module other
fn B() int { return 1 }`,
		},
		Code: "S1158", File: "app/orders/main.sec",
		Message: `source directory app/orders requires module orders`,
	},
	{
		Name:  "duplicate declaration in two files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
			"app/orders/b.sec": `module orders
fn B() int { return 3 }`,
		},
		Code: "S1221", File: "app/orders/b.sec",
		Message: `duplicate function`,
	},
	{
		Name:  "overload across files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B(1) }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
			"app/orders/b.sec": `module orders
fn B(x: int) int { return x }`,
		},
	},
	{
		Name:  "alias",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import o "app/orders"
fn main() int { return o.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "alias hides default",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import o "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1313", File: "main.sec",
		Message: `orders.B uses module orders`,
	},
	{
		Name:  "two modules with one name",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import (
 "sales/order"
 co "customer/order"
)
fn main() int { return order.A() + co.A() }`,
			"sales/order/a.sec": `module order
fn A() int { return 1 }`,
			"customer/order/a.sec": `module order
fn A() int { return 2 }`,
		},
	},
	{
		Name:  "two modules with one name, different members",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import (
 "sales/order"
 co "customer/order"
)
fn main() int { return order.A() + co.B() }`,
			"sales/order/a.sec": `module order
fn A() int { return 1 }`,
			"customer/order/a.sec": `module order
fn B() int { return 2 }`,
		},
	},
	{
		Name:  "same name wrong member",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import (
 "sales/order"
 co "customer/order"
)
fn main() int { return order.B() }`,
			"sales/order/a.sec": `module order
fn A() int { return 1 }`,
			"customer/order/a.sec": `module order
fn B() int { return 2 }`,
		},
		Code: "S1157", File: "main.sec",
		Message: `order.B`,
	},
	{
		Name:  "same name types",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import (
 "sales/order"
 co "customer/order"
)
fn main() int {
 let a := order.T{X: 1}
 let b := co.T{Y: 2}
 return a.X + b.Y }`,
			"sales/order/a.sec": `module order
type T struct { X: int }`,
			"customer/order/a.sec": `module order
type T struct { Y: int }`,
		},
	},
	{
		Name:  "sibling import invisible",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return use() }`,
			"other.sec": `module main
fn use() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1313", File: "other.sec",
		Message: `orders.B uses module orders`,
	},
	{
		Name:  "sibling different aliases",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import a "app/orders"
fn main() int { return use() + a.B() }`,
			"other.sec": `module main
import b "app/orders"
fn use() int { return b.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "sibling alias swapped",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import x "app/one"
fn main() int { return use() + x.A() }`,
			"other.sec": `module main
import x "app/two"
fn use() int { return x.B() }`,
			"app/one/a.sec": `module one
fn A() int { return 1 }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "function needs its qualifier",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1157", File: "main.sec",
		Message: `unknown function or type B`,
	},
	{
		Name:  "type needs its qualifier",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { let x: T := T{X: 1}
 return 0 }`,
			"app/orders/a.sec": `module orders
type T struct { X: int }`,
		},
		Code: "", File: "main.sec",
		Message: `unknown type T`,
	},
	{
		Name:  "constant needs its qualifier",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return Limit }`,
			"app/orders/a.sec": `module orders
let Limit := 4`,
		},
		Code: "", File: "main.sec",
		Message: `undefined variable Limit`,
	},
	{
		Name:  "same let name",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
let Limit := 5
fn main() int { return Limit + orders.Limit }`,
			"app/orders/a.sec": `module orders
let Limit := 4`,
		},
	},
	{
		Name:  "import is not re-exported",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return two.B() }`,
			"app/orders/a.sec": `module orders
import "app/two"
fn B() int { return two.B() }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
		Code: "S1313", File: "main.sec",
		Message: `two.B uses module two`,
	},
	{
		Name:  "import is not a member of the importer",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.two.B() }`,
			"app/orders/a.sec": `module orders
import "app/two"
fn B() int { return two.B() }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
		Code: "S1157", File: "main.sec",
		Message: `orders.two.B`,
	},
	{
		Name:  "module imports another module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
import "app/two"
fn B() int { return two.B() }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "diamond",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import (
"app/l"
"app/r"
)
fn main() int { return l.B() + r.B() }`,
			"app/l/a.sec": `module l
import "app/two"
fn B() int { return two.B() }`,
			"app/r/a.sec": `module r
import "app/two"
fn B() int { return two.B() }`,
			"app/two/a.sec": `module two
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "direct cycle",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/l"
fn main() int { return l.B() }`,
			"app/l/a.sec": `module l
import "app/r"
fn B() int { return r.B() }`,
			"app/r/a.sec": `module r
import "app/l"
fn B() int { return l.B() }`,
		},
		Code: "S1312", File: "app/l/a.sec",
		Message: `app/l -> app/r -> app/l`,
	},
	{
		Name:  "indirect cycle",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/l"
fn main() int { return l.B() }`,
			"app/l/a.sec": `module l
import "app/r"
fn B() int { return r.B() }`,
			"app/r/a.sec": `module r
import "app/s"
fn B() int { return s.B() }`,
			"app/s/a.sec": `module s
import "app/l"
fn B() int { return l.B() }`,
		},
		Code: "S1312", File: "app/l/a.sec",
		Message: `app/l -> app/r -> app/s -> app/l`,
	},
	{
		Name:  "relative path",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "./orders"
fn main() int { return 0 }`,
			"orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "parse", File: "main.sec",
		Message: `traversal components`,
	},
	{
		Name:  "path with other letter case",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/Orders"
fn main() int { return 0 }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1051", File: "main.sec",
		Message: `unresolved import "app/Orders"`,
	},
	{
		Name:  "platform no fallback",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "platform/mine"
fn main() int { return 0 }`,
			"platform/mine/a.sec": `module mine
fn B() int { return 1 }`,
		},
		Code: "S1051", File: "main.sec",
		Message: `unresolved import "platform/mine"`,
	},
	{
		Name:  "stdlib not replaced",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "io"
fn main() int { return io.B() }`,
			"io/a.sec": `module io
fn B() int { return 1 }`,
		},
		Code: "S1157", File: "main.sec",
		Message: `unknown function or type io.B`,
	},
	{
		Name:  "missing module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return 0 }`,
			"app/orders/a.sec": `fn B() int { return 1 }`,
		},
		Code: "S1001", File: "main.sec",
		Message: `a.sec has no module declaration`,
	},
	{
		Name:  "missing import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/nope"
fn main() int { return 0 }`,
		},
		Code: "S1051", File: "main.sec",
		Message: `unresolved import "app/nope"`,
	},
	{
		Name:  "import shadowed by param",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn f(orders: int) int { return orders }
fn main() int { return f(1) }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1104", File: "main.sec",
		Message: `parameter orders shadows visible import orders`,
	},
	{
		Name:  "import shadowed by let",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { let orders := 1
 return orders }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1057", File: "main.sec",
		Message: `local declaration orders shadows visible import orders`,
	},
	{
		Name:  "import collides fn",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn orders() int { return 1 }
fn main() int { return orders() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1220", File: "main.sec",
		Message: `already declares as a function`,
	},
	{
		Name:  "import collides type",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import Orders "app/orders"
type Orders struct { X: int }
fn main() int { return 0 }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1220", File: "main.sec",
		Message: `already declares as a type`,
	},
	{
		Name:  "public exposes internal",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.Q() }`,
			"app/orders/a.sec": `module orders
fn Q() int { return 0 }
type _T struct { X: int }
fn B(x: ref _T) int { return x.X }`,
		},
		Code: "S1314", File: "app/orders/a.sec",
		Message: `public B exposes _T`,
	},
	{
		Name:  "public field exposes internal",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.Q() }`,
			"app/orders/a.sec": `module orders
fn Q() int { return 0 }
type _T struct { X: int }
type U struct { A: _T }`,
		},
		Code: "S1314", File: "app/orders/a.sec",
		Message: `public A exposes _T`,
	},
	{
		Name:  "internal access fn",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders._b() }`,
			"app/orders/a.sec": `module orders
fn _b() int { return 1 }`,
		},
		Code: "", File: "main.sec",
		Message: `function orders._b is not accessible from module main`,
	},
	{
		Name:  "file private sibling",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { return __b() }`,
			"other.sec": `module main
fn __b() int { return 1 }`,
		},
		Code: "", File: "main.sec",
		Message: `function __b is not accessible`,
	},
	{
		Name:  "unused import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return 0 }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S3104", File: "main.sec",
		Message: `is never used in this source file`,
	},
	{
		Name:  "enum/iface/impl through alias",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import o "app/orders"
type D struct { }
impl D implements o.I { fn G() int { return 2 } }
fn main() int {
 let e := o.E.B
 let t := o.T{X: 1}
 let d := D{}
 if e == o.E.B { return t.Get() }
 return d.G() }`,
			"app/orders/a.sec": `module orders
enum E { A, B }
interface I { fn G() int }
type T struct { X: int }
impl T { fn Get() int { return self.X } }`,
		},
	},
	{
		Name:  "self import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.sec": `module orders
import "app/orders"
fn B() int { return 1 }`,
		},
		Code: "S1218", File: "app/orders/a.sec",
		Message: `cannot import itself`,
	},
	{
		Name:  "duplicate import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
import o "app/orders"
fn main() int { return o.B() + orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1217", File: "main.sec",
		Message: `already imported`,
	},
	{
		Name:  "qualifier collision",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "sales/order"
import "customer/order"
fn main() int { return order.A() }`,
			"sales/order/a.sec": `module order
fn A() int { return 1 }`,
			"customer/order/a.sec": `module order
fn A() int { return 1 }`,
		},
		Code: "S1220", File: "main.sec",
		Message: `binds qualifier order`,
	},
	{
		Name:  "internal directory inside",
		Entry: "app/x/main.sec",
		Files: map[string]string{
			"app/x/main.sec": `module x
import "app/internal/two"
fn A() int { return two.B() }`,
			"app/internal/two/a.sec": `module two
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "internal directory outside",
		Entry: "other/x/main.sec",
		Files: map[string]string{
			"other/x/main.sec": `module x
import "app/internal/two"
fn A() int { return two.B() }`,
			"app/internal/two/a.sec": `module two
fn B() int { return 1 }`,
		},
		Code: "S1149", File: "other/x/main.sec",
		Message: `internal modules are accessible only below`,
	},
	{
		Name:  "absolute path",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "/app/orders"
fn main() int { return 0 }`,
		},
		Code: "parse", File: "main.sec",
		Message: `must not be absolute`,
	},
	{
		Name:  "import shadowed by generic parameter",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import Orders "app/orders"
fn f[Orders](x: Orders) Orders { return x }
fn main() int { return f(1) + Orders.B() }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1105", File: "main.sec",
		Message: `shadows visible import Orders`,
	},
	{
		Name:  "import shadowed in another file only",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() + g(1) }`,
			"other.sec": `module main
fn g(orders: int) int { return orders }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
	},
	{
		Name:  "import collides with a declaration of another file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"other.sec": `module main
type orders struct { X: int }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "S1220", File: "main.sec",
		Message: `already declares as a type`,
	},
	{
		Name:  "surface through result, constraint and variant",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.Q() }`,
			"app/orders/a.sec": `module orders
fn Q() int { return 0 }
type _T struct { X: int }
type U union { A(list[_T]) B }`,
		},
		Code: "S1314", File: "app/orders/a.sec",
		Message: `public A exposes _T`,
	},
	{
		Name:  "surface of a public constant",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.Q() }`,
			"app/orders/a.sec": `module orders
fn Q() int { return 0 }
type _T struct { X: int }
let D := _T{X: 1}`,
		},
		Code: "S1314", File: "app/orders/a.sec",
		Message: `public D exposes _T`,
	},
	{
		Name:  "internal signatures may use internal types",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.Q() }`,
			"app/orders/a.sec": `module orders
type _T struct { X: int }
type U struct { _a: _T, N: int }
impl U { fn _get() int { return self._a.X } }
fn _q(x: ref _T) int { return x.X }
fn Q() int { let t := _T{X: 1}
 return _q(ref t) }`,
		},
	},
	{
		Name:  "entry named main outside cmd, two files",
		Entry: "tools/x/main.sec",
		Files: map[string]string{
			"tools/x/main.sec": `module main
fn main() int { return Two() }`,
			"tools/x/two.sec": `module main
fn Two() int { return 2 }`,
		},
	},
	{
		Name:  "entry and library module in one directory",
		Entry: "tools/x/main.sec",
		Files: map[string]string{
			"tools/x/main.sec": `module main
fn main() int { return 0 }`,
			"tools/x/two.sec": `module x
fn Two() int { return 2 }`,
		},
		Code: "S1158", File: "tools/x/main.sec",
		Message: `two.sec declares x`,
	},
	{
		Name:  "main and library module in the project root",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { return 0 }`,
			"other.sec": `module two
fn Two() int { return 2 }`,
		},
		Code: "S1148", File: "other.sec",
		Message: `root module declares "two"`,
	},
	{
		Name:  "one source file as a module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/token"
import "app/scanner"
fn main() int { return token.A() + scanner.B() }`,
			"app/token.sec": `module token
fn A() int { return 1 }`,
			"app/scanner.sec": `module scanner
import "app/token"
fn B() int { return token.A() }`,
		},
	},
	{
		Name:  "module without a source for the target",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.windows.sec": `#target(os: "windows", arch: "arm64")
module orders
fn B() int { return 1 }`,
		},
		Code: "S1051", File: "main.sec",
		Message: `import "app/orders" has no source file for target linux-amd64`,
	},
	{
		Name:  "target selects the source of a module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders.B() }`,
			"app/orders/a.windows.sec": `#target(os: "windows", arch: "arm64")
module orders
import "app/nowhere"
fn B() int { return nowhere.A() }`,
			"app/orders/a.linux.sec": `#target(os: "linux", arch: "amd64")
module orders
import "app/two"
fn B() int { return two.A() }`,
			"app/two/a.sec": `module two
fn A() int { return 1 }`,
		},
	},
	{
		Name:  "unreachable module is not read",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { return 0 }`,
			"app/broken/a.sec": `module broken
fn B( { return`,
		},
	},
	{
		Name:  "forward references between files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
type A struct { b: B }
fn main() int { return Make().b.X }`,
			"a.sec": `module main
fn Make() A { return A{b: Base} }`,
			"z.sec": `module main
let Base := B{X: Start}
let Start := 3
type B struct { X: int }`,
		},
	},
	{
		Name:  "wildcard import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import * "app/orders"
fn main() int { return 0 }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "parse", File: "main.sec",
		Message: `expected next token to be "STRING"`,
	},
	{
		Name:  "selective import",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders" { B }
fn main() int { return 0 }`,
			"app/orders/a.sec": `module orders
fn B() int { return 1 }`,
		},
		Code: "parse", File: "main.sec",
		Message: `unexpected token "{"`,
	},
	{
		Name:  "private type of another file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { let t := __T{X: 1}
 return t.X }`,
			"two.sec": `module main
type __T struct { X: int }
fn F() int { return __T{X: 1}.X }`,
		},
		Code: "", File: "main.sec",
		Message: `type __T is private to another source file`,
	},
	{
		Name:  "private constant of another file",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { return __n }`,
			"two.sec": `module main
let __n := 3
fn F() int { return __n }`,
		},
		Code: "", File: "main.sec",
		Message: `undefined variable __n`,
	},
	{
		Name:  "internal constant of another module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/orders"
fn main() int { return orders._n }`,
			"app/orders/a.sec": `module orders
let _n := 3
fn B() int { return _n }`,
		},
		Code: "", File: "main.sec",
		Message: `orders._n is not visible outside module orders`,
	},
	{
		Name:  "internal declarations across files",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
fn main() int { let t := _T{X: _n}
 return t.X + _f() }`,
			"two.sec": `module main
type _T struct { X: int }
let _n := 3
fn _f() int { return 1 }`,
		},
	},
	{
		Name:  "generic interface inherits across modules",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source[T] { fn Put(x: T) int }
type B struct { n: int }
impl B implements Both[int] { fn Get() int { return self.n }
 fn Put(x: int) int { return self.n + x } }
fn use[S: lib.Source[int]](s: S) int { return s.Get() }
fn main() int { let b := B{n: 1}
 return b.Get() + use(b) }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
	},
	{
		Name:  "inherited generic requirement gets the argument",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source[T] { fn Put(x: T) int }
type B struct { n: int }
impl B implements Both[int] { fn Get() string { return "a" }
 fn Put(x: int) int { return self.n + x } }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
		Code: "S1107", File: "main.sec",
		Message: `method Get does not match interface Both`,
	},
	{
		Name:  "inherited requirement of another module is missing",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source[T] { fn Put(x: T) int }
type B struct { n: int }
impl B implements Both[int] { fn Put(x: int) int { return self.n + x } }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
		Code: "S1106", File: "main.sec",
		Message: `type B implements Both but is missing method Get`,
	},
	{
		Name:  "inherited interface with too many arguments",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source[T, T] { fn Put(x: T) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
		Code: "S1193", File: "main.sec",
		Message: `lib.Source requires 1 generic arguments, got 2`,
	},
	{
		Name:  "inherited generic interface without arguments",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source { fn Put(x: T) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
		Code: "S1193", File: "main.sec",
		Message: `lib.Source requires 1 generic arguments, got 0`,
	},
	{
		Name:  "inheriting interface lacks the constraint",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib.Source[T] { fn Put(x: T) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Named { fn Name() int }
interface Source[T: Named] { fn Get() T }`,
		},
		Code: "S1274", File: "main.sec",
		Message: `type T does not satisfy constraint lib.Named for T`,
	},
	{
		Name:  "inherited argument breaks the constraint",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both implements lib.Source[int] { fn Put(x: int) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Named { fn Name() int }
interface Source[T: Named] { fn Get() T }`,
		},
		Code: "S1274", File: "main.sec",
		Message: `type int does not satisfy constraint lib.Named for T`,
	},
	{
		Name:  "two instances of one inherited interface",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both implements lib.Source[int], lib.Source[string] { fn Put(x: int) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }`,
		},
		Code: "S1107", File: "main.sec",
		Message: `inherited interface method Get conflicts in Both`,
	},
	{
		Name:  "diamond of differing instances",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both implements lib.L[int], lib.R[string] { fn Put(x: int) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface Source[T] { fn Get() T }
interface L[T] implements Source[T] {}
interface R[T] implements Source[T] {}`,
		},
		Code: "S1107", File: "main.sec",
		Message: `inherited interface method Get conflicts in Both`,
	},
	{
		Name:  "inherited interface is module-internal",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
interface Both[T] implements lib._Source[T] { fn Put(x: T) int }
fn main() int { return 0 }`,
			"app/lib/a.sec": `module lib
interface _Source[T] { fn Get() T }`,
		},
		Code: "", File: "main.sec",
		Message: `type lib._Source is not accessible from module main`,
	},
	{
		Name:  "one instance made in two modules",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
import "app/two"
fn f(b: lib.Box[int]) int { return b.V }
fn main() int { return f(two.Make()) + f(lib.Box[int]{V: 2}) }`,
			"app/lib/a.sec": `module lib
type Box[T] struct { V: T }`,
			"app/two/a.sec": `module two
import b "app/lib"
fn Make() b.Box[int] { return b.Box[int]{V: 1} }`,
		},
	},
	{
		Name:  "instance over a type of a third module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
import "app/two"
fn f(b: lib.Box[two.K]) int { return b.V.N }
fn main() int { return f(two.Make()) }`,
			"app/lib/a.sec": `module lib
type Box[T] struct { V: T }`,
			"app/two/a.sec": `module two
import b "app/lib"
type K struct { N: int }
fn Make() b.Box[K] { return b.Box[K]{V: K{N: 1}} }`,
		},
	},
	{
		Name:  "instances over same-named types differ",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
import "app/two"
type K struct { N: int }
fn f(b: lib.Box[K]) int { return b.V.N }
fn main() int { return f(two.Make()) }`,
			"app/lib/a.sec": `module lib
type Box[T] struct { V: T }`,
			"app/two/a.sec": `module two
import b "app/lib"
type K struct { N: int }
fn Make() b.Box[K] { return b.Box[K]{V: K{N: 1}} }`,
		},
		Code: "", File: "main.sec",
		Message: `argument 1 to f must be lib.Box[K], got lib.Box[two.K]`,
	},
	{
		Name:  "same-named templates differ",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
import "app/two"
fn f(b: lib.Box[int]) int { return b.V }
fn main() int { return f(two.Box[int]{V: 1}) }`,
			"app/lib/a.sec": `module lib
type Box[T] struct { V: T }`,
			"app/two/a.sec": `module two
type Box[T] struct { V: T }`,
		},
		Code: "", File: "main.sec",
		Message: `argument 1 to f must be lib.Box[int], got two.Box[int]`,
	},
	{
		Name:  "template body uses its own module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/lib"
fn _h() int { return 9 }
fn main() int { return lib.Id(1) }`,
			"app/lib/a.sec": `module lib
fn Id[T](x: T) int { return _h() }
fn _h() int { return 1 }`,
		},
	},
	{
		Name:  "write a variable of another module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import l "app/lib"
fn main() int { l.Total = 2
 l.Total += 1
 l.Where.X = 3
 let r := ref mut l.Where
 r.X = 4
 return 0 }`,
			"app/lib/a.sec": `module lib
type P struct { X: int }
let Fixed := 1
let mut Total := 1
let mut _hidden := 1
let mut Where := P{X: 1}
fn H() int { return _hidden }`,
		},
	},
	{
		Name:  "module variables read later files and other modules",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import "app/two"
fn main() int { return two.Sum - 12 }`,
			"app/two/a.sec": `module two
let mut Sum := After + Later`,
			"app/two/b.sec": `module two
import "app/lib"
let After := lib.Total + 8
let Later := lib.Total + 2
let Total := lib.Total + 20`,
			"app/lib/a.sec": `module lib
let Total := 1`,
		},
	},
	{
		Name:  "write a constant of another module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import l "app/lib"
fn main() int { l.Fixed = 2
 return 0 }`,
			"app/lib/a.sec": `module lib
type P struct { X: int }
let Fixed := 1
let mut Total := 1
let mut _hidden := 1
let mut Where := P{X: 1}
fn H() int { return _hidden }`,
		},
		Code: "", File: "main.sec",
		Message: `cannot assign to immutable static storage`,
	},
	{
		Name:  "write an internal variable of another module",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import l "app/lib"
fn main() int { l._hidden = 2
 return 0 }`,
			"app/lib/a.sec": `module lib
type P struct { X: int }
let Fixed := 1
let mut Total := 1
let mut _hidden := 1
let mut Where := P{X: 1}
fn H() int { return _hidden }`,
		},
		Code: "", File: "main.sec",
		Message: `lib._hidden is not visible outside module lib`,
	},
	{
		Name:  "borrow a constant of another module mutably",
		Entry: "main.sec",
		Files: map[string]string{
			"main.sec": `module main
import l "app/lib"
fn main() int { let r := ref mut l.Fixed
 discard r
 return 0 }`,
			"app/lib/a.sec": `module lib
type P struct { X: int }
let Fixed := 1
let mut Total := 1
let mut _hidden := 1
let mut Where := P{X: 1}
fn H() int { return _hidden }`,
		},
		Code: "", File: "main.sec",
		Message: `Fixed`,
	},
}
