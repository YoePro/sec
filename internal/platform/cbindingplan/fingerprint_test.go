package cbindingplan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/platform/target"
)

const bindingManifest = `[project]
name = "demo"

[variant.linux-amd64]
os = "linux"
arch = "amd64"
abi = "gnu"
c_runtime = "glibc"
c_bindings = { id = "demo.hosted-c" }
`

const bindingPackage = `schema_version = 1

[bindings]
id = "demo.hosted-c"
version = "1.0.0"
source_root = "sec/platform"

[modules]
common = ["c/common", "c/more"]

[environments.linux-amd64-glibc]
os = "linux"
arch = "amd64"
abi = "gnu"
c_runtime = "glibc"
modules = ["c/linux"]
`

// The fingerprint of a plan changes with the declarations of the selected
// modules and with nothing else, and a selected module that no longer reads
// rejects the plan instead of leaving an earlier result valid.
// Rules: MD-021 correction §§ 8.8(1)-(3), 9(2).
func TestBindingFingerprintFollowsDeclarations(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const (
		common = "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::uint)\n"
		linux  = "module linux\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n"
	)
	write(".sec/sec.toml", bindingManifest)
	write(".sec/platform/c-bindings.toml", bindingPackage)
	write("sec/platform/c/common/common.sec", common)
	write("sec/platform/c/more/more.sec", "module more\n")
	write("sec/platform/c/linux/linux.sec", linux)
	platform := target.Target{OS: "linux", Arch: "amd64"}
	fingerprint := func() string {
		t.Helper()
		plan, problems := Resolve(root, "", platform)
		if plan == nil || len(problems) != 0 {
			t.Fatalf("no plan: %v", problems)
		}
		return plan.Resolution.Fingerprint
	}
	first := fingerprint()

	for _, same := range []struct{ name, file, text string }{
		{"comments and layout", "sec/platform/c/linux/linux.sec", "// sizes\nmodule linux\n\n\n@cAlias( name: \"c::stddef::size_t\",  target: c::ulong ) // 64 bits\n"},
		{"module order", ".sec/platform/c-bindings.toml", strings.Replace(bindingPackage, `"c/common", "c/more"`, `"c/more", "c/common"`, 1)},
		{"a test source", "sec/platform/c/linux/linux_test.sec", "module linux\n"},
		{"a source outside the selection", "sec/platform/c/windows/windows.sec", "module windows\n"},
	} {
		write(same.file, same.text)
		if fingerprint() != first {
			t.Errorf("%s changed the fingerprint", same.name)
		}
	}
	for _, other := range []struct{ name, file, text string }{
		{"another target", "sec/platform/c/linux/linux.sec", strings.Replace(linux, "ulong", "ulong_long", 1)},
		{"another alias", "sec/platform/c/linux/linux.sec", linux + "@cAlias(name: \"c::stddef::ptrdiff_t\", target: c::long)\n"},
		{"a declaration of a common module", "sec/platform/c/more/more.sec", "module more\n\nextern \"C\" type Handle struct\n"},
		{"another layer", ".sec/platform/c-bindings.toml", strings.NewReplacer(`"c/common", "c/more"`, `"c/common"`, `["c/linux"]`, `["c/linux", "c/more"]`).Replace(bindingPackage)},
	} {
		before, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(other.file)))
		if err != nil {
			t.Fatal(err)
		}
		write(other.file, other.text)
		if fingerprint() == first {
			t.Errorf("%s kept the fingerprint", other.name)
		}
		write(other.file, string(before))
		if fingerprint() != first {
			t.Errorf("%s: undoing the edit did not restore the fingerprint", other.name)
		}
	}
	if err := os.RemoveAll(filepath.Join(root, "sec", "platform", "c", "linux")); err != nil {
		t.Fatal(err)
	}
	if plan, problems := Resolve(root, "", platform); plan != nil || len(problems) != 1 || !strings.Contains(problems[0], "c-bindings.missing-module") {
		t.Errorf("a missing module: %v %v", plan, problems)
	}
}
