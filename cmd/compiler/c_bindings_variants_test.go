package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// One project, four Variants: each gets the binding environment of its own
// target, a Variant without one fails alone, and no tool, header or library
// of the host is consulted, since none can be found.
// Rules: MD-021 correction §§ 8.7(2)-(3), 9(2); rules/platform/platform_model.md — § 31(1).
func TestVariantsResolveTheirOwnCBindings(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	variant := func(target, os, arch, abi, runtime string) string {
		return "[variant." + target + "]\nos = \"" + os + "\"\narch = \"" + arch + "\"\nabi = \"" + abi + "\"\nc_runtime = \"" + runtime +
			"\"\nc_bindings = { id = \"demo.hosted-c\", version = \"=1.0.0\" }\n\n"
	}
	root := writeCBindingProject(t, "[version]\nmajor = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = \"[major].[minor].[revision]\"\n\n"+
		variant("linux-amd64", "linux", "amd64", "gnu", "glibc")+variant("linux-arm64", "linux", "arm64", "gnu", "musl")+
		variant("windows-amd64", "windows", "amd64", "msvc", "ucrt")+variant("linux-riscv64", "linux", "riscv64", "gnu", "glibc"))
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	metadata, err := os.ReadFile(filepath.Join(root, ".sec", "platform", "c-bindings.toml"))
	if err != nil {
		t.Fatal(err)
	}
	write(".sec/platform/c-bindings.toml", string(metadata)+`
[environments.linux-arm64-musl]
os = "linux"
arch = "arm64"
abi = "gnu"
c_runtime = "musl"
modules = ["c/musl"]

[environments.windows-amd64-ucrt]
os = "windows"
arch = "amd64"
abi = "msvc"
c_runtime = "ucrt"
modules = ["c/ucrt"]
`)
	write("sec/platform/c/musl/musl.sec", "module musl\n\n@cAlias(name: \"c::wchar::wchar_t\", target: c::uint)\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n")
	write("sec/platform/c/ucrt/ucrt.sec", "module ucrt\n\n@cAlias(name: \"c::wchar::wchar_t\", target: c::ushort)\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong_long)\n")
	write("sec/platform/c/linux/amd64/wchar.sec", "module amd64\n\n@cAlias(name: \"c::wchar::wchar_t\", target: c::int)\n")
	write("app/app.sec", `module app

extern "C" fn Fill(value: c::wchar::wchar_t, count: c::stddef::size_t) void

fn main() int {
    Fill(c::wchar::wchar_t(65), c::stddef::size_t(3))
    return 0
}
`)
	// Windows and RISC-V have a semantic plan and no native emission yet.
	t.Setenv("PATH", t.TempDir())
	source := filepath.Join(root, "app", "app.sec")
	for _, test := range []struct{ command, target, want string }{
		{"emit-llvm", "linux-amd64", "@Fill(i32, i64)"},
		{"emit-llvm", "linux-arm64", "@Fill(i32, i64)"},
		{"emit-ir", "linux-amd64", "app::Fill(c::int,c::ulong)"},
		{"emit-ir", "linux-arm64", "app::Fill(c::uint,c::ulong)"},
		{"emit-ir", "windows-amd64", "app::Fill(c::ushort,c::ulong_long)"},
	} {
		ir, stderr, code := runCLIForDiagnostics(t, test.command, source, "--target", test.target, "-o", "-")
		if code != 0 || !strings.Contains(ir, test.want) {
			t.Errorf("%s %s: exit %d, want %s\n%s%s", test.command, test.target, code, test.want, stderr, ir)
		}
	}
	if out, stderr, code := runCLIForDiagnostics(t, "emit-ir", source, "--target", "linux-riscv64", "-o", "-"); code != 3 || !strings.Contains(out+stderr, "Variant linux-riscv64: c-bindings.no-candidate") {
		t.Errorf("a Variant without an environment: exit %d %s%s", code, out, stderr)
	}
}
