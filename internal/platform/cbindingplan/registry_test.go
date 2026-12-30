package cbindingplan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/platform/target"
)

// The packages the compiler ships are candidates beside the project's own:
// chosen by the same rules, trusted under their own name, and never replaced
// by a project package that borrows it.
// Rules: MD-021 correction §§ 8.2(1)-(3), 8.5(2), 8.8(1).
func TestDistributedBindingPackages(t *testing.T) {
	const metadata = "schema_version = 1\n\n[bindings]\nid = \"demo.hosted-c\"\nversion = \"1.0.0\"\nsource_root = \"modules\"\n\n" +
		"[environments.linux-amd64-glibc]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nmodules = [\"c/linux\"]\n"
	const source = "module linux\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n"
	const shipped = DistributedDirectory + "/demo.hosted-c/1.0.0/"
	const own = ".sec/platform/c-bindings.toml"
	manifest := func(selector string) string {
		return strings.Replace(bindingManifest, "c_bindings = { id = \"demo.hosted-c\" }\n", selector, 1)
	}
	for _, test := range []struct {
		name, selector string
		compiler       map[string]string
		project        map[string]string
		origin, want   string // the origin of the selected package, or the problem
	}{
		{"selected by id", "c_bindings = { id = \"demo.hosted-c\" }\n",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source}, nil, "compiler", ""},
		{"the only fit without a selector", "",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source}, nil, "compiler", ""},
		{"no package at all", "c_bindings = { id = \"demo.hosted-c\" }\n", nil, nil, "", "c-bindings.unknown-package"},
		{"the project copy is the same", "c_bindings = { id = \"demo.hosted-c\" }\n",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source},
			map[string]string{own: metadata, "modules/c/linux/linux.sec": "// copied\n" + source}, "compiler", ""},
		{"the project copy declares something else", "c_bindings = { id = \"demo.hosted-c\" }\n",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source},
			map[string]string{own: metadata, "modules/c/linux/linux.sec": strings.Replace(source, "ulong", "uint", 1)}, "", "c-bindings.identity-conflict"},
		{"another version in the project", "",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source},
			map[string]string{own: strings.Replace(metadata, "1.0.0", "1.1.0", 1), "modules/c/linux/linux.sec": source}, "", ""},
		{"another version, pinned", "c_bindings = { id = \"demo.hosted-c\", version = \"=1.0.0\" }\n",
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source},
			map[string]string{own: strings.Replace(metadata, "1.0.0", "1.1.0", 1), "modules/c/linux/linux.sec": source}, "compiler", ""},
		{"a directory that names another version", "c_bindings = { id = \"demo.hosted-c\" }\n",
			map[string]string{shipped + PackageFile: strings.Replace(metadata, "1.0.0", "2.0.0", 1)}, nil, "", "it states the identity demo.hosted-c@2.0.0"},
		{"a broken package nobody asked for", "",
			map[string]string{shipped + PackageFile: "nonsense"}, nil, "", ""},
		{"a project directory posing as the compiler's", "c_bindings = { id = \"demo.hosted-c\" }\n", nil,
			map[string]string{shipped + PackageFile: metadata, shipped + "modules/c/linux/linux.sec": source}, "", "c-bindings.unknown-package"},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler, root := t.TempDir(), t.TempDir()
			for base, files := range map[string]map[string]string{compiler: test.compiler, root: test.project} {
				for name, text := range files {
					path := filepath.Join(base, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest(test.selector)), 0o644); err != nil {
				t.Fatal(err)
			}
			previous := compilerSourceRoot
			compilerSourceRoot = func() string { return compiler }
			defer func() { compilerSourceRoot = previous }()

			plan, problems := Resolve(root, "", target.Target{OS: "linux", Arch: "amd64"})
			if test.origin == "" {
				if plan != nil || test.want == "" && len(problems) != 0 || test.want != "" && !strings.Contains(strings.Join(problems, "\n"), test.want) {
					t.Fatalf("plan %+v, problems %v, want %q", plan, problems, test.want)
				}
				return
			}
			if plan == nil || len(problems) != 0 {
				t.Fatalf("no plan: %v", problems)
			}
			base := map[string]string{"compiler": compiler, "project": root}[test.origin]
			if plan.Resolution.Origin != test.origin || len(plan.Files) != 1 || !strings.HasPrefix(plan.Files[0].Path, base) {
				t.Errorf("origin %q, files %v, want %q below %s", plan.Resolution.Origin, plan.Files, test.origin, base)
			}
		})
	}
}
