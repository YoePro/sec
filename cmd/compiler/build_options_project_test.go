package main

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/project"
)

// oneVariantProject is the CLI project with one Variant and extra text in
// its [target.worker] table and at the end of the manifest.
func oneVariantProject(t *testing.T, target, extra string) (string, string) {
	t.Helper()
	root, path, tool := buildCLIProject(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), "variants=['first', 'second']\n", "variants=['first']\n"+target, 1) + extra
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	return root, tool
}

// projects.md § 26(7)–(10): [target.<name>].output is where the artifact is
// published, and an unsafe or shared destination stops the build before
// anything is written.
func TestBuildCLIOutputPath(t *testing.T) {
	root, tool := oneVariantProject(t, "output='out/tools/worker'\n", "")
	if output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool); err != nil {
		t.Fatal(output, err)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "tools", "worker")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "bin")); !os.IsNotExist(err) {
		t.Fatalf("the derived path was also written: %v", err)
	}
	if output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool, "--profile", "release"); err == nil || !strings.Contains(output, "profile release") {
		t.Fatalf("one output served two profiles: %s", output)
	}

	outside := t.TempDir()
	linked, tool := oneVariantProject(t, "output='out/worker'\n", "")
	if err := os.Symlink(outside, filepath.Join(linked, "out")); err != nil {
		t.Skip(err)
	}
	output, err := runBuildCLIInDirectory(t, linked, "worker", "--clang", tool, "--keep-llvm", "--keep-mlir")
	if err == nil || !strings.Contains(output, "inside the Project") {
		t.Fatalf("a link out of the Project was followed: %s", output)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("files were written outside the Project: %v", entries)
	}
	manifest, _ := os.ReadFile(filepath.Join(linked, ".sec", "sec.toml"))
	if !strings.Contains(string(manifest), "build=10 ") {
		t.Fatal("a rejected build committed a build number")
	}

	shared, tool := oneVariantProject(t, "output='out/worker'\n", "[profile.release]\n")
	if output, err := runBuildCLIInDirectory(t, shared, "worker", "--clang", tool); err == nil || !strings.Contains(output, "would hold both") {
		t.Fatalf("colliding output accepted: %s", output)
	}
}

// projects.md §§ 22(6)–(12): an option the toolchain cannot provide, or that
// is no option, stops the build; nothing weaker is built instead.
func TestBuildCLIOptions(t *testing.T) {
	for _, test := range []struct{ name, extra, want string }{
		{"optimization", "[profile.debug]\noptimization='speed'\n", `[profile.debug].optimization = "speed" is not supported`},
		{"debug", "[profile.debug]\ndebug='full'\n", `[profile.debug].debug = "full" is not supported`},
		{"lto", "[profile.debug]\nlto='thin'\n", `[profile.debug].lto = "thin" is not supported`},
		{"value", "[profile.debug]\nlto='fat'\n", `must be "none", "thin" or "full"`},
		{"replaced key", "[profile.debug]\nbackend='mlir'\n", "one compilation track"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, tool := oneVariantProject(t, "", test.extra)
			output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool)
			if err == nil || !strings.Contains(output, test.want) {
				t.Fatalf("want %q, got %v:\n%s", test.want, err, output)
			}
			if _, err := os.Stat(filepath.Join(root, "bin")); !os.IsNotExist(err) {
				t.Fatal("a rejected build wrote output")
			}
		})
	}
	// Another profile's unsupported option does not matter here.
	root, tool := oneVariantProject(t, "", "[profile.debug]\nstrip=true\n[profile.release]\noptimization='speed'\n")
	if output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool); err != nil {
		t.Fatal(output, err)
	}
}

// projects.md § 22(9): strip leaves the symbol table out of the image.
func TestBuildCLIStrip(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil || hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("needs clang on linux-amd64")
	}
	for _, strip := range []string{"false", "true"} {
		root, _ := oneVariantProject(t, "", "[profile.debug]\nstrip="+strip+"\n")
		if output, err := runBuildCLIInDirectory(t, root, "worker"); err != nil {
			t.Fatal(output, err)
		}
		artifact := filepath.Join(root, "bin", "worker", "first", "debug", "worker")
		image, err := elf.Open(artifact)
		if err != nil {
			t.Fatal(err)
		}
		_, symbols := image.Symbols()
		_ = image.Close()
		if stripped := symbols != nil; stripped != (strip == "true") {
			t.Fatalf("strip = %s: %v", strip, symbols)
		}
		run := exec.Command(artifact)
		if _ = run.Run(); run.ProcessState == nil || run.ProcessState.ExitCode() != 7 {
			t.Fatalf("strip = %s: %v", strip, run.ProcessState)
		}
	}
}

// projects.md § 22(9)–(10): strip is refused where it is not implemented.
func TestUnsupportedBuildOptions(t *testing.T) {
	for _, target := range []CompilerTarget{{OS: "linux", Arch: "arm64"}, {OS: "windows", Arch: "amd64"}, {OS: "macos", Arch: "arm64"}} {
		options, problems := project.ResolveBuildOptions("[build]\nstrip = true\ndebug_placement = \"separate\"\n", "", "", "")
		if len(problems) != 0 {
			t.Fatal(problems)
		}
		rejected := unsupportedBuildOptions(options, target)
		if (target.OS == "linux") != (len(rejected) == 0) {
			t.Fatalf("%s: %v", target.String(), rejected)
		}
		for _, problem := range rejected {
			if problem.ID != diagnostics.ConfigurationBuildOptionUnsupported || !strings.Contains(problem.Message, "[build].strip") {
				t.Fatal(problem)
			}
		}
	}
}

// destruction.md § 11.2(4)–(6), target_profiles.md § 41C: a plan that forbids
// ownership bookkeeping stops the build only where the paths disagree.
func TestBuildCLIForbiddenOwnershipBookkeeping(t *testing.T) {
	const source = `module main
type Buf struct { id: int }
impl Buf { free { } }
fn Make(n: int) Option[Buf] {
    if n == 0 { return None }
    return Some(Buf { id: n })
}
fn Eat(-> b: Buf) int { return b.id }
fn main() int {
    let found := Make(7)
    let mut n := 0
    match found {
        Some(b) => { n = Eat(<-b) }
        None => {}
    }
    let last := Buf { id: 1 }
    if n == 0 { discard last }%s
    return n
}
`
	for _, test := range []struct{ name, policy, rest, want string }{
		{"paths disagree", "forbidden", "", "S1325"},
		{"paths agree", "forbidden", " else { discard last }", ""},
		{"allowed", "allowed", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, tool := oneVariantProject(t, "", "[profile.debug]\nownership_bookkeeping='"+test.policy+"'\n")
			if err := os.WriteFile(filepath.Join(root, "cmd", "worker", "main.sec"), []byte(strings.Replace(source, "%s", test.rest, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool)
			if test.want == "" {
				if err != nil {
					t.Fatal(output, err)
				}
				return
			}
			if err == nil || !strings.Contains(output, test.want) || !strings.Contains(output, "last") {
				t.Fatalf("want %s, got %v:\n%s", test.want, err, output)
			}
			if _, err := os.Stat(filepath.Join(root, "bin")); !os.IsNotExist(err) {
				t.Fatal("a rejected build wrote output")
			}
		})
	}
}
